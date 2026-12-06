package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	bridgeTaskDirName  = "prabu-v2"
	bridgeTaskTimeout  = 30 * time.Minute
	bridgeConnectWait  = 10 * time.Second
	mcpProtocolVersion = "2024-11-05"
)

// omoRPCSocketPath resolves the omo RPC host socket path for a home
// directory. Overridable in tests to keep the unix socket path under the
// OS limit.
var omoRPCSocketPath = func(home string) string {
	return filepath.Join(home, ".omo", "agent", "rpc", "rpc.sock")
}

// omoBridgeSessionDir holds per-task session files created by the bridge.
func omoBridgeSessionDir(home string) string {
	return filepath.Join(home, ".omo", "agent", "sessions", bridgeTaskDirName)
}

var taskIDPattern = regexp.MustCompile(`[^a-zA-Z0-9-]+`)

// taskSessionPath derives a per-task session file path from the task text.
// One session file per task keeps concurrent tasks on independent session
// locks instead of the v1 single shared session.
func taskSessionPath(home, task string) string {
	id := taskIDPattern.ReplaceAllString(strings.ToLower(task), "-")
	id = strings.Trim(id, "-")
	if len(id) > 48 {
		id = id[:48]
	}
	if id == "" {
		id = fmt.Sprintf("task-%d", time.Now().UnixNano())
	}
	return filepath.Join(omoBridgeSessionDir(home), id+".jsonl")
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
	ClientMessageID string          `json:"clientMessageId,omitempty"`
	ClientTurnID    string          `json:"clientTurnId,omitempty"`
	SessionPath     string          `json:"sessionPath,omitempty"`
	Message         json.RawMessage `json:"message,omitempty"`
	// extension_ui_response fields
	UIRequestID string          `json:"uiRequestId,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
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
	path := omoRPCSocketPath(home)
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

// bridgeTaskResult is what omo_task reports back to the MCP caller.
type bridgeTaskResult struct {
	SessionID        string            `json:"sessionId"`
	SessionPath      string            `json:"sessionPath"`
	Reply            string            `json:"reply"`
	Questions        []pendingQuestion `json:"pendingQuestions,omitempty"`
	ExecutionBlocked bool              `json:"executionBlocked,omitempty"`
}

type pendingQuestion struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Detail json.RawMessage `json:"detail,omitempty"`
}

// runBridgeTask opens (or reuses) a per-task session, sends the task as a
// prompt, and waits for the turn to finish. It returns the assistant reply
// text plus any question UI requests raised during the turn.
func runBridgeTask(ctx context.Context, home, task string) (bridgeTaskResult, error) {
	conn, err := dialOmoHost(home)
	if err != nil {
		return bridgeTaskResult{}, err
	}
	defer conn.conn.Close()

	sessionPath := taskSessionPath(home, task)
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		return bridgeTaskResult{}, fmt.Errorf("create bridge session directory: %w", err)
	}

	if err := conn.call(rpcEnvelope{Type: "open_session", SessionPath: sessionPath}); err != nil {
		return bridgeTaskResult{}, err
	}
	var openEvents []rpcEvent
	resp, err := conn.awaitResponse(conn.nextID, &openEvents)
	if err != nil {
		return bridgeTaskResult{}, fmt.Errorf("open OMO session: %w", err)
	}
	if resp.Success == nil || !*resp.Success {
		return bridgeTaskResult{}, fmt.Errorf("open OMO session: %s", resp.Error)
	}
	var openData struct {
		SessionID string `json:"sessionId"`
	}
	if len(resp.Data) > 0 {
		_ = json.Unmarshal(resp.Data, &openData)
	}

	encodedTask, err := json.Marshal(task)
	if err != nil {
		return bridgeTaskResult{}, fmt.Errorf("encode task brief: %w", err)
	}
	if err := conn.call(rpcEnvelope{
		Type:            "prompt",
		SessionID:       openData.SessionID,
		ClientMessageID: fmt.Sprintf("prabu-%d", time.Now().UnixNano()),
		ClientTurnID:    fmt.Sprintf("prabu-turn-%d", time.Now().UnixNano()),
		Message:         encodedTask,
	}); err != nil {
		return bridgeTaskResult{}, err
	}
	var events []rpcEvent
	promptResp, err := conn.awaitResponse(conn.nextID, &events)
	if err != nil {
		return bridgeTaskResult{}, fmt.Errorf("run OMO task: %w", err)
	}
	if promptResp.Success == nil || !*promptResp.Success {
		return bridgeTaskResult{}, fmt.Errorf("run OMO task: %s", promptResp.Error)
	}
	events = append(events, conn.drainTurnEvents()...)

	result := bridgeTaskResult{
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
				if text := assistantText(msg.Content); text != "" {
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
	result.ExecutionBlocked = replyIndicatesBlockedExecution(result.Reply)
	return result, nil
}

// replyIndicatesBlockedExecution matches the refusal phrasings omo uses when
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

func replyIndicatesBlockedExecution(reply string) bool {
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

// assistantText extracts plain text from an assistant content array.
func assistantText(content json.RawMessage) string {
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

// runBridgeStatus reports whether the OMO RPC host is reachable.
func runBridgeStatus(ctx context.Context, home string) (map[string]any, error) {
	path := omoRPCSocketPath(home)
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

// runBridgeAnswer answers a pending question UI request.
func runBridgeAnswer(ctx context.Context, home, questionID, answer string) (map[string]any, error) {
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

// runBridge implements `prabu bridge`: an MCP stdio server exposing the
// three delegation tools to ZeroClaw.
func runBridge(ctx context.Context, args []string, streams cliStreams) error {
	flags := newFlagSet("bridge", streams)
	var home string
	flags.StringVar(&home, "home", "", "home directory of the OMO RPC host")
	if err := parseFlags(flags, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	home, err := resolveHome(home)
	if err != nil {
		return err
	}
	return serveMCP(ctx, streams, home)
}

// mcpRequest is the JSON-RPC-shaped MCP envelope.
type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// serveMCP runs the MCP stdio protocol loop with the bridge tools.
func serveMCP(ctx context.Context, streams cliStreams, home string) error {
	reader := bufio.NewReader(streams.in)
	encoder := json.NewEncoder(streams.out)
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
				"serverInfo":      map[string]any{"name": "prabu-bridge", "version": version},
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
		var res bridgeTaskResult
		res, callErr = runBridgeTask(ctx, home, args.Task)
		result = res
	case "omo_status":
		result, callErr = runBridgeStatus(ctx, home)
	case "omo_answer":
		var args struct {
			QuestionID string `json:"questionId"`
			Answer     string `json:"answer"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.QuestionID == "" || args.Answer == "" {
			return mcpError(req.ID, -32602, "questionId and answer are required")
		}
		result, callErr = runBridgeAnswer(ctx, home, args.QuestionID, args.Answer)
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
