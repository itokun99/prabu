package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/itokun99/prabu/internal/paths"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Version is set by the main package (ldflags).
var Version string

const (
	bridgeTaskTimeout  = 30 * time.Minute
	bridgeConnectWait  = 10 * time.Second
	mcpProtocolVersion = "2024-11-05"
)

// OmoRPCSocketPath resolves the omo RPC host socket path for a home
// directory. Overridable in tests to keep the unix socket path under the
// OS limit.
var OmoRPCSocketPath = func(home string) string {
	return filepath.Join(home, paths.OMORPCSocketRelPath)
}

// paths.OMOBridgeSessionDir holds per-task session files created by the bridge.

var taskIDPattern = regexp.MustCompile(`[^a-zA-Z0-9-]+`)

// TaskSessionPath derives a per-task session file path from the task text.
// One session file per task keeps concurrent tasks on independent session
// locks instead of the v1 single shared session.
func TaskSessionPath(home, task string) string {
	id := taskIDPattern.ReplaceAllString(strings.ToLower(task), "-")
	id = strings.Trim(id, "-")
	if len(id) > 48 {
		id = id[:48]
	}
	if id == "" {
		id = fmt.Sprintf("task-%d", time.Now().UnixNano())
	}
	return filepath.Join(paths.OMOBridgeSessionDir(home), id+".jsonl")
}

// rpcEnvelope is one line of the omo RPC wire protocol.
type rpcEnvelope struct {
	ID        int             `json:"id,omitempty"`
	Type      string          `json:"type"`
	SessionID string          `json:"sessionId,omitempty"`
	Command   string          `json:"command,omitempty"`
	Success   *bool           `json:"success,omitempty"`
	Error     string          `json:"error,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Client    string          `json:"client,omitempty"`
	// prompt command fields
	ClientMessageID  string          `json:"clientMessageId,omitempty"`
	ClientTurnID     string          `json:"clientTurnId,omitempty"`
	DurableSessionID string          `json:"durableSessionId,omitempty"`
	SessionPath      string          `json:"sessionPath,omitempty"`
	Message          json.RawMessage `json:"message,omitempty"`
	// extension_ui_response fields
	UIRequestID string          `json:"uiRequestId,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	// interrupt fields
	TurnID string `json:"turnId,omitempty"`
	// get_entries fields
	Tail    int  `json:"tail,omitempty"`
	Observe bool `json:"observe,omitempty"`
	// open_session field: a retained session detaches instead of closing when
	// its client disconnects, so work cut by zeroclaw's 600s MCP timeout keeps
	// running and stays reachable by omo_tail.
	RetainOnDisconnect bool `json:"retain_on_disconnect,omitempty"`
}

// rpcEvent is a server-initiated event line.
type rpcEvent struct {
	Type       string          `json:"type"`
	ID         int             `json:"id,omitempty"`
	ForRequest int             `json:"for_request,omitempty"`
	Message    json.RawMessage `json:"message,omitempty"`
	Method     string          `json:"method,omitempty"`
	UIID       string          `json:"id_str,omitempty"`
	Role       string          `json:"role,omitempty"`
	SessionID  string          `json:"sessionId,omitempty"`
}

// omoConn is a live connection to the omo RPC host.
type omoConn struct {
	conn    net.Conn
	scanner *bufio.Scanner
	writeMu sync.Mutex
	nextID  int
	home    string
}

// dialOmoHost connects to the omo RPC host socket.
func dialOmoHost(home string) (*omoConn, error) {
	path := OmoRPCSocketPath(home)
	conn, err := net.DialTimeout("unix", path, bridgeConnectWait)
	if err != nil {
		return nil, fmt.Errorf("connect to OMO RPC host socket %s: %w", path, err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	c := &omoConn{conn: conn, scanner: scanner, home: home}
	if err := c.call(rpcEnvelope{Type: "set_client_info", Client: "prabu-bridge"}); err != nil {
		conn.Close()
		return nil, err
	}
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		var env rpcEnvelope
		if json.Unmarshal(line, &env) == nil && env.Type == "response" && env.Command == "set_client_info" {
			break
		}
	}
	return c, nil
}

func (c *omoConn) readLine() ([]byte, error) {
	if !c.scanner.Scan() {
		if err := c.scanner.Err(); err != nil {
			return nil, fmt.Errorf("read OMO RPC line: %w", err)
		}
		return nil, io.EOF
	}
	return c.scanner.Bytes(), nil
}

// call sends one request envelope and returns its id.
func (c *omoConn) call(env rpcEnvelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.nextID++
	env.ID = c.nextID
	line, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("encode OMO RPC request: %w", err)
	}
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write OMO RPC request: %w", err)
	}
	return nil
}

// awaitResponse reads events until the response for requestID arrives.
// Pending question UI requests are collected along the way.
func (c *omoConn) awaitResponse(requestID int, events *[]rpcEvent) (*rpcEnvelope, error) {
	deadline := time.Now().Add(bridgeTaskTimeout)
	for time.Now().Before(deadline) {
		_ = c.conn.SetReadDeadline(time.Now().Add(bridgeTaskTimeout))
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		var env rpcEnvelope
		if json.Unmarshal(line, &env) != nil {
			continue
		}
		switch {
		case env.Type == "response" && env.ID == requestID:
			return &env, nil
		case env.Type == "response":
			continue
		default:
			if events != nil {
				var ev rpcEvent
				if json.Unmarshal(line, &ev) == nil && ev.Type != "" {
					*events = append(*events, ev)
				}
			}
		}
	}
	return nil, fmt.Errorf("timed out waiting for OMO RPC response to request %d", requestID)
}

// BridgeTaskResult is what omo_task reports back to the MCP caller.
type BridgeTaskResult struct {
	SessionID        string            `json:"sessionId"`
	SessionPath      string            `json:"sessionPath"`
	Reply            string            `json:"reply"`
	Running          bool              `json:"running,omitempty"`
	Questions        []pendingQuestion `json:"pendingQuestions,omitempty"`
	ExecutionBlocked bool              `json:"executionBlocked,omitempty"`
}

type pendingQuestion struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Detail json.RawMessage `json:"detail,omitempty"`
}

// RunBridgeTask opens (or reuses) a per-task session, sends the task as a
// prompt, and waits for the turn to finish. It returns the assistant reply
// text plus any question UI requests raised during the turn.
func RunBridgeTask(ctx context.Context, home, task string) (BridgeTaskResult, error) {
	conn, err := dialOmoHost(home)
	if err != nil {
		return BridgeTaskResult{}, err
	}
	defer conn.conn.Close()

	sessionPath := TaskSessionPath(home, task)
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		return BridgeTaskResult{}, fmt.Errorf("create bridge session directory: %w", err)
	}

	if err := conn.call(rpcEnvelope{Type: "open_session", SessionPath: sessionPath, RetainOnDisconnect: true}); err != nil {
		return BridgeTaskResult{}, err
	}
	var openEvents []rpcEvent
	resp, err := conn.awaitResponse(conn.nextID, &openEvents)
	if err != nil {
		return BridgeTaskResult{}, fmt.Errorf("open OMO session: %w", err)
	}
	if resp.Success == nil || !*resp.Success {
		return BridgeTaskResult{}, fmt.Errorf("open OMO session: %s", resp.Error)
	}
	var openData struct {
		SessionID string `json:"sessionId"`
	}
	if len(resp.Data) > 0 {
		_ = json.Unmarshal(resp.Data, &openData)
	}

	encodedTask, err := json.Marshal(task)
	if err != nil {
		return BridgeTaskResult{}, fmt.Errorf("encode task brief: %w", err)
	}
	if err := conn.call(rpcEnvelope{
		Type:            "prompt",
		SessionID:       openData.SessionID,
		ClientMessageID: fmt.Sprintf("prabu-%d", time.Now().UnixNano()),
		ClientTurnID:    fmt.Sprintf("prabu-turn-%d", time.Now().UnixNano()),
		Message:         encodedTask,
	}); err != nil {
		return BridgeTaskResult{}, err
	}
	var events []rpcEvent
	promptResp, err := conn.awaitResponse(conn.nextID, &events)
	if err != nil {
		return BridgeTaskResult{}, fmt.Errorf("run OMO task: %w", err)
	}
	if promptResp.Success == nil || !*promptResp.Success {
		return BridgeTaskResult{}, fmt.Errorf("run OMO task: %s", promptResp.Error)
	}
	events = append(events, conn.drainTurnEvents()...)

	result := BridgeTaskResult{
		SessionID:   openData.SessionID,
		SessionPath: sessionPath,
	}
	var questions []pendingQuestion
	for _, ev := range events {
		switch ev.Type {
		case "message_end", "message_start":
			var msg struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			}
			_ = json.Unmarshal(ev.Message, &msg)
			if msg.Role == "assistant" && ev.Type == "message_end" {
				if text := AssistantText(msg.Content); text != "" {
					result.Reply = text
				}
			}
		case "extension_ui_request":
			if ev.Method == "question" || ev.Method == "ask" {
				questions = append(questions, pendingQuestion{ID: ev.UIID, Method: ev.Method, Detail: ev.Message})
			}
		}
	}
	result.Questions = questions
	result.ExecutionBlocked = ReplyIndicatesBlockedExecution(result.Reply)
	// A tool call can outlast the quiet window: the turn may still be running and no
	// assistant text exists yet. Say so instead of returning an empty reply the
	// assistant would report as a finished task with no output.
	result.Running = result.Reply == "" && result.SessionID != ""
	return result, nil
}

// ReplyIndicatesBlockedExecution matches the refusal phrasings omo uses when
// it executes nothing because the brief itself closed off its execution
// channel (forbidding eval/codemode, or naming an unavailable transport).
// Distinguishing this from a bridge/RPC failure keeps the assistant from
// misreporting a brief-authoring defect as infrastructure breakage.
var blockedExecutionMarkers = []string{
	"No command was run",
	"I can't run the command",
	"I can’t run the command",
	"no transport",
	"No tool was called",
	"no command was executed",
}

func ReplyIndicatesBlockedExecution(reply string) bool {
	if reply == "" {
		return false
	}
	for _, marker := range blockedExecutionMarkers {
		if strings.Contains(reply, marker) {
			return true
		}
	}
	return false
}

// drainTurnEvents reads the async event stream after the prompt response
// until the assistant's turn settles: it stops when an assistant message_end
// with text has been seen and no further events arrive within the quiet
// window, or when the overall grace window closes.
func (c *omoConn) drainTurnEvents() []rpcEvent {
	const quietWindow = 8 * time.Second
	const graceWindow = 5 * time.Minute
	var events []rpcEvent
	deadline := time.Now().Add(graceWindow)
	for time.Now().Before(deadline) {
		_ = c.conn.SetReadDeadline(time.Now().Add(quietWindow))
		line, err := c.readLine()
		if err != nil {
			return events
		}
		var ev rpcEvent
		if json.Unmarshal(line, &ev) != nil || ev.Type == "" || ev.Type == "response" {
			continue
		}
		events = append(events, ev)
		if ev.Type == "message_end" {
			var msg struct {
				Role string `json:"role"`
			}
			_ = json.Unmarshal(ev.Message, &msg)
			if msg.Role == "assistant" {
				return events
			}
		}
	}
	return events
}

// AssistantText extracts plain text from an assistant content array.
func AssistantText(content json.RawMessage) string {
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if len(content) == 0 || json.Unmarshal(content, &parts) != nil {
		return ""
	}
	var texts []string
	for _, part := range parts {
		if part.Type == "text" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// RunBridgeStatus reports whether the OMO RPC host is reachable.
func RunBridgeStatus(ctx context.Context, home string) (map[string]any, error) {
	path := OmoRPCSocketPath(home)
	info, err := os.Stat(path)
	status := map[string]any{
		"socket":    path,
		"reachable": err == nil && info.Mode()&os.ModeSocket != 0,
	}
	if err == nil {
		conn, dialErr := dialOmoHost(home)
		if dialErr == nil {
			conn.conn.Close()
			status["host"] = "reachable"
		} else {
			status["host"] = "unreachable"
			status["error"] = dialErr.Error()
		}
	}
	return status, nil
}

// RunBridgeTail returns the newest entries of an OMO session so a task cut by
// zeroclaw's 600s MCP timeout can be inspected instead of guessed. get_entries
// is on the unattached read allow-list, so no attach_session is needed.
//
// A sessionId is a per-host-epoch routing handle: once the bridge process that
// started the task exits, that handle answers unknown_session. sessionPath
// survives, so a tail should carry the path omo_task reported.
func RunBridgeTail(ctx context.Context, home, sessionID, sessionPath string, limit int) (map[string]any, error) {
	conn, err := dialOmoHost(home)
	if err != nil {
		return nil, err
	}
	defer conn.conn.Close()

	if limit <= 0 {
		limit = 50
	}

	read := func(reference string) (*rpcEnvelope, error) {
		if err := conn.call(rpcEnvelope{Type: "get_entries", SessionID: reference, Tail: limit, Observe: true}); err != nil {
			return nil, err
		}
		return conn.awaitResponse(conn.nextID, nil)
	}

	resp, err := read(sessionID)
	if err == nil && (resp.Success == nil || !*resp.Success) {
		err = fmt.Errorf("read OMO session %s: %s", sessionID, resp.Error)
	}
	if err != nil && sessionPath != "" {
		// Reopen the parked session so this host can read it again; open_session
		// resumes a known transcript and yields a fresh routing handle.
		if reopenErr := conn.call(rpcEnvelope{Type: "open_session", SessionPath: sessionPath}); reopenErr == nil {
			openResp, openErr := conn.awaitResponse(conn.nextID, nil)
			if openErr == nil && openResp.Success != nil && *openResp.Success {
				var openData struct {
					SessionID string `json:"sessionId"`
				}
				_ = json.Unmarshal(openResp.Data, &openData)
				if openData.SessionID != "" {
					sessionID = openData.SessionID
					resp, err = read(sessionID)
					if err == nil && (resp.Success == nil || !*resp.Success) {
						err = fmt.Errorf("read OMO session %s: %s", sessionID, resp.Error)
					}
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}

	var data struct {
		Entries []struct {
			ID         string          `json:"id"`
			Type       string          `json:"type"`
			CustomType string          `json:"customType"`
			Message    json.RawMessage `json:"message"`
		} `json:"entries"`
		LeafID any `json:"leafId"`
	}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &data); err != nil {
			return nil, fmt.Errorf("decode OMO session entries: %w", err)
		}
	}

	entries := make([]map[string]any, 0, len(data.Entries))
	for _, entry := range data.Entries {
		item := map[string]any{"id": entry.ID, "type": entry.Type}
		if entry.CustomType != "" {
			item["customType"] = entry.CustomType
		}
		var message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if len(entry.Message) > 0 && json.Unmarshal(entry.Message, &message) == nil {
			if message.Role != "" {
				item["role"] = message.Role
			}
			if text := AssistantText(message.Content); text != "" {
				item["text"] = text
			}
		}
		entries = append(entries, item)
	}
	return map[string]any{
		"sessionId":   sessionID,
		"sessionPath": sessionPath,
		"entries":     entries,
		"leafId":      data.LeafID,
	}, nil
}

// RunBridgeInterrupt stops the running turn of an OMO session. interrupt is
// attachment-gated, so the bridge attaches using the ids list_sessions reports
// (routing handle and durable id differ once a host restarts).
func RunBridgeInterrupt(ctx context.Context, home, sessionID, sessionPath, turnID string) (map[string]any, error) {
	conn, err := dialOmoHost(home)
	if err != nil {
		return nil, err
	}
	defer conn.conn.Close()

	handle, durable, err := conn.resolveSession(sessionID, sessionPath)
	if err != nil {
		return nil, err
	}
	if err := conn.call(rpcEnvelope{Type: "attach_session", SessionID: handle, DurableSessionID: durable}); err != nil {
		return nil, err
	}
	attachResp, err := conn.awaitResponse(conn.nextID, nil)
	if err != nil {
		return nil, fmt.Errorf("attach OMO session %s: %w", handle, err)
	}
	if attachResp.Success == nil || !*attachResp.Success {
		return nil, fmt.Errorf("attach OMO session %s: %s", handle, attachResp.Error)
	}

	if err := conn.call(rpcEnvelope{Type: "interrupt", SessionID: handle, TurnID: turnID}); err != nil {
		return nil, err
	}
	resp, err := conn.awaitResponse(conn.nextID, nil)
	if err != nil {
		return nil, fmt.Errorf("interrupt OMO session %s: %w", handle, err)
	}
	if resp.Success == nil || !*resp.Success {
		return nil, fmt.Errorf("interrupt OMO session %s: %s", handle, resp.Error)
	}

	result := map[string]any{"sessionId": handle, "interrupted": false}
	var data struct {
		Interrupted bool   `json:"interrupted"`
		TurnID      string `json:"turnId"`
	}
	if len(resp.Data) > 0 && json.Unmarshal(resp.Data, &data) == nil {
		result["interrupted"] = data.Interrupted
		if data.TurnID != "" {
			result["turnId"] = data.TurnID
		}
	}
	if data.Interrupted {
		return result, nil
	}

	// interrupt only stops a turn that is actively streaming. A session waiting
	// on a background child reports interrupted:false, and abort is what ends
	// that turn.
	if err := conn.call(rpcEnvelope{Type: "abort", SessionID: handle}); err != nil {
		return nil, err
	}
	abortResp, err := conn.awaitResponse(conn.nextID, nil)
	if err != nil {
		return nil, fmt.Errorf("abort OMO session %s: %w", handle, err)
	}
	if abortResp.Success != nil && *abortResp.Success {
		result["interrupted"] = true
		result["aborted"] = true
	}
	return result, nil
}

// resolveSession maps any session reference the caller holds onto the pair
// attach_session expects: the routing handle and the transcript's durable id.
// list_sessions reports both; open_session answers the handle as data.sessionId
// and the durable id as data.state.sessionId. The path is tried first because a
// routing handle dies with the bridge process and the path does not.
func (c *omoConn) resolveSession(reference, sessionPath string) (handle, durable string, err error) {
	if err := c.call(rpcEnvelope{Type: "list_sessions"}); err != nil {
		return "", "", err
	}
	resp, err := c.awaitResponse(c.nextID, nil)
	if err != nil {
		return "", "", fmt.Errorf("list OMO sessions: %w", err)
	}
	if resp.Success == nil || !*resp.Success {
		return "", "", fmt.Errorf("list OMO sessions: %s", resp.Error)
	}
	var data struct {
		Sessions []struct {
			SessionID        string `json:"sessionId"`
			DurableSessionID string `json:"durableSessionId"`
			SessionPath      string `json:"sessionPath"`
		} `json:"sessions"`
	}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &data); err != nil {
			return "", "", fmt.Errorf("decode OMO session list: %w", err)
		}
	}
	for _, session := range data.Sessions {
		byRef := reference != "" && (session.SessionID == reference || session.DurableSessionID == reference)
		byPath := reference == "" && sessionPath != "" && session.SessionPath == sessionPath
		if !byRef && !byPath {
			continue
		}
		durable = session.DurableSessionID
		if durable == "" {
			durable = session.SessionID
		}
		return session.SessionID, durable, nil
	}
	if sessionPath != "" {
		if err := c.call(rpcEnvelope{Type: "open_session", SessionPath: sessionPath}); err != nil {
			return "", "", err
		}
		openResp, err := c.awaitResponse(c.nextID, nil)
		if err != nil {
			return "", "", fmt.Errorf("reopen OMO session %s: %w", sessionPath, err)
		}
		if openResp.Success == nil || !*openResp.Success {
			return "", "", fmt.Errorf("reopen OMO session %s: %s", sessionPath, openResp.Error)
		}
		var openData struct {
			SessionID string `json:"sessionId"`
			State     struct {
				SessionID string `json:"sessionId"`
			} `json:"state"`
		}
		_ = json.Unmarshal(openResp.Data, &openData)
		if openData.SessionID != "" {
			if openData.State.SessionID != "" {
				return openData.SessionID, openData.State.SessionID, nil
			}
			return openData.SessionID, openData.SessionID, nil
		}
	}
	return "", "", fmt.Errorf("unknown OMO session %s", reference)
}

// RunBridgeAnswer answers a pending question UI request.
func RunBridgeAnswer(ctx context.Context, home, questionID, answer string) (map[string]any, error) {
	conn, err := dialOmoHost(home)
	if err != nil {
		return nil, err
	}
	defer conn.conn.Close()

	payload, err := json.Marshal(map[string]any{
		"type":   "answer",
		"answer": answer,
	})
	if err != nil {
		return nil, fmt.Errorf("encode OMO answer: %w", err)
	}
	if err := conn.call(rpcEnvelope{
		Type:        "extension_ui_response",
		UIRequestID: questionID,
		Payload:     payload,
	}); err != nil {
		return nil, err
	}
	resp, err := conn.awaitResponse(conn.nextID, nil)
	if err != nil {
		return nil, fmt.Errorf("submit OMO answer: %w", err)
	}
	if resp.Success == nil || !*resp.Success {
		return nil, fmt.Errorf("submit OMO answer: %s", resp.Error)
	}
	return map[string]any{"answered": questionID}, nil
}

// mcpRequest is the JSON-RPC-shaped MCP envelope.
type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// ServeMCP runs the MCP stdio protocol loop with the bridge tools.
func ServeMCP(ctx context.Context, in io.Reader, out io.Writer, home string) error {
	reader := bufio.NewReader(in)
	encoder := json.NewEncoder(out)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return nil
		}
		var req mcpRequest
		if json.Unmarshal(line, &req) != nil || req.JSONRPC != "2.0" {
			continue
		}
		switch req.Method {
		case "initialize":
			_ = encoder.Encode(mcpResult(req.ID, map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "prabu-bridge", "version": Version},
			}))
		case "notifications/initialized", "initialized":
		case "ping":
			_ = encoder.Encode(mcpResult(req.ID, map[string]any{}))
		case "tools/list":
			_ = encoder.Encode(mcpResult(req.ID, map[string]any{"tools": bridgeTools()}))
		case "tools/call":
			_ = encoder.Encode(bridgeToolCall(ctx, home, req))
		default:
			if len(req.ID) > 0 {
				_ = encoder.Encode(mcpError(req.ID, -32601, "method not found"))
			}
		}
	}
}

func bridgeTools() []map[string]any {
	return []map[string]any{
		{
			"name":        "omo_task",
			"description": "Delegate a complete task brief to OMO Native through the prabu RPC bridge. Each task runs in its own session. Returns the assistant reply and any questions OMO raised for the user.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"task": map[string]any{"type": "string", "description": "Complete technical task brief in English."},
				},
				"required": []string{"task"},
			},
		},
		{
			"name":        "omo_status",
			"description": "Check the OMO RPC host: socket presence and reachability.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "omo_tail",
			"description": "Read the newest entries of an OMO session returned by omo_task. Use it after a long task is cut by zeroclaw's 600s MCP timeout to see what actually ran instead of guessing.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sessionId":   map[string]any{"type": "string", "description": "sessionId from the omo_task result (valid only in the host epoch that produced it)."},
					"sessionPath": map[string]any{"type": "string", "description": "sessionPath from the omo_task result; survives a bridge restart and is preferred."},
					"limit":       map[string]any{"type": "integer", "description": "Newest entries to return (default 50)."},
				},
			},
		},
		{
			"name":        "omo_interrupt",
			"description": "Stop the running turn of an OMO session, e.g. a delegated task that outlived its caller.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sessionId":   map[string]any{"type": "string", "description": "sessionId from the omo_task result."},
					"sessionPath": map[string]any{"type": "string", "description": "sessionPath from the omo_task result; preferred after a bridge restart."},
					"turnId":      map[string]any{"type": "string", "description": "Optional turn to interrupt; the running turn by default."},
				},
			},
		},
		{
			"name":        "omo_answer",
			"description": "Answer a question OMO raised (from omo_task output) so the task can continue.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"questionId": map[string]any{"type": "string"},
					"answer":     map[string]any{"type": "string"},
				},
				"required": []string{"questionId", "answer"},
			},
		},
	}
}

func bridgeToolCall(ctx context.Context, home string, req mcpRequest) map[string]any {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return mcpError(req.ID, -32602, "invalid params")
	}
	var result any
	var callErr error
	switch params.Name {
	case "omo_task":
		var args struct {
			Task string `json:"task"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.Task == "" {
			return mcpError(req.ID, -32602, "task is required")
		}
		var res BridgeTaskResult
		res, callErr = RunBridgeTask(ctx, home, args.Task)
		result = res
	case "omo_status":
		result, callErr = RunBridgeStatus(ctx, home)
	case "omo_tail":
		var args struct {
			SessionID   string `json:"sessionId"`
			SessionPath string `json:"sessionPath"`
			Limit       int    `json:"limit"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || (args.SessionID == "" && args.SessionPath == "") {
			return mcpError(req.ID, -32602, "sessionId or sessionPath is required")
		}
		result, callErr = RunBridgeTail(ctx, home, args.SessionID, args.SessionPath, args.Limit)
	case "omo_interrupt":
		var args struct {
			SessionID   string `json:"sessionId"`
			SessionPath string `json:"sessionPath"`
			TurnID      string `json:"turnId"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || (args.SessionID == "" && args.SessionPath == "") {
			return mcpError(req.ID, -32602, "sessionId or sessionPath is required")
		}
		result, callErr = RunBridgeInterrupt(ctx, home, args.SessionID, args.SessionPath, args.TurnID)
	case "omo_answer":
		var args struct {
			QuestionID string `json:"questionId"`
			Answer     string `json:"answer"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.QuestionID == "" || args.Answer == "" {
			return mcpError(req.ID, -32602, "questionId and answer are required")
		}
		result, callErr = RunBridgeAnswer(ctx, home, args.QuestionID, args.Answer)
	default:
		return mcpError(req.ID, -32602, "unknown tool "+params.Name)
	}
	if callErr != nil {
		return mcpResult(req.ID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": "ERROR: " + callErr.Error()}},
			"isError": true,
		})
	}
	encoded, _ := json.MarshalIndent(result, "", "  ")
	return mcpResult(req.ID, map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(encoded)}},
	})
}

func mcpResult(id json.RawMessage, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func mcpError(id json.RawMessage, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}
