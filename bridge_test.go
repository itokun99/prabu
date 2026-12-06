package main

import (
	"bufio"
	"encoding/json"
	"github.com/itokun99/prabu/internal/paths"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskSessionPath_sanitizesAndScopesToBridgeDir(t *testing.T) {
	home := t.TempDir()
	path := taskSessionPath(home, "Deploy the Astro frontend to Vercel!! (with cache)")
	if !strings.HasPrefix(path, paths.OMOBridgeSessionDir(home)) {
		t.Fatalf("task session must live in the bridge directory: %s", path)
	}
	base := filepath.Base(path)
	if strings.ContainsAny(base, "!() ") {
		t.Fatalf("task session name must be sanitized: %s", base)
	}
	if !strings.HasSuffix(base, ".jsonl") {
		t.Fatalf("task session must be a jsonl file: %s", base)
	}
}

func TestTaskSessionPath_fallsBackForEmptyTask(t *testing.T) {
	home := t.TempDir()
	path := taskSessionPath(home, "!!!")
	if filepath.Base(path) == "!!!.jsonl" {
		t.Fatal("unsanitizable task must fall back to a generated id")
	}
	if !strings.HasPrefix(path, paths.OMOBridgeSessionDir(home)) {
		t.Fatalf("fallback session must still be scoped: %s", path)
	}
}

func TestAssistantText_extractsTextParts(t *testing.T) {
	content := json.RawMessage(`[{"type":"text","text":"one"},{"type":"toolCall","id":"x"},{"type":"text","text":"two"}]`)
	if got := assistantText(content); got != "one\ntwo" {
		t.Fatalf("assistantText = %q", got)
	}
	if got := assistantText(nil); got != "" {
		t.Fatalf("assistantText(nil) = %q", got)
	}
}

func TestBridgeMCP_initializeToolsListAndUnknownMethod(t *testing.T) {
	home := t.TempDir()
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"bogus"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"omo_task","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"omo_status","arguments":{}}}`,
	}, "\n") + "\n"
	var output strings.Builder
	streams := cliStreams{in: strings.NewReader(input), out: &output, err: os.Stderr}
	if err := serveMCP(t.Context(), streams, home); err != nil {
		t.Fatalf("serveMCP: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	responses := map[string]map[string]any{}
	for _, line := range lines {
		var env struct {
			ID     json.Number     `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  map[string]any  `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("non-JSON MCP output line: %q", line)
		}
		if env.ID == "" {
			continue
		}
		responses[env.ID.String()] = map[string]any{"result": env.Result, "error": env.Error}
	}
	if len(responses) != 6 {
		t.Fatalf("expected 6 responses, got %d: %v", len(responses), lines)
	}
	init := responses["1"]
	if init == nil || !json.Valid(init["result"].(json.RawMessage)) {
		t.Fatalf("initialize response malformed: %v", init)
	}
	var initResult struct {
		ServerInfo map[string]string `json:"serverInfo"`
	}
	_ = json.Unmarshal(init["result"].(json.RawMessage), &initResult)
	if initResult.ServerInfo["name"] != "prabu-bridge" {
		t.Fatalf("serverInfo.name = %q", initResult.ServerInfo["name"])
	}
	var listResult struct {
		Tools []map[string]any `json:"tools"`
	}
	_ = json.Unmarshal(responses["2"]["result"].(json.RawMessage), &listResult)
	if len(listResult.Tools) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(listResult.Tools))
	}
	if responses["3"]["error"] == nil {
		t.Fatal("unknown method must return a JSON-RPC error")
	}
	if responses["4"]["error"] == nil {
		t.Fatal("unknown tool must return an error")
	}
	if responses["5"]["error"] == nil {
		t.Fatal("missing task argument must return an error")
	}
	statusResult := string(responses["6"]["result"].(json.RawMessage))
	if !strings.Contains(statusResult, "reachable") {
		t.Fatalf("omo_status result must report reachability: %s", statusResult)
	}
}

func TestRunBridgeTask_reportsHostUnreachable(t *testing.T) {
	home := t.TempDir()
	_, err := runBridgeTask(t.Context(), home, "probe")
	if err == nil || !strings.Contains(err.Error(), "connect to OMO RPC host socket") {
		t.Fatalf("expected dial error, got: %v", err)
	}
}

// fakeOmoHost serves a minimal RPC host for bridge tests: open_session,
// prompt (echo turn), and extension_ui_response.
type fakeOmoHost struct {
	listener net.Listener
	received []map[string]any
}

func startFakeOmoHost(t *testing.T, home string) *fakeOmoHost {
	t.Helper()
	realResolver := omoRPCSocketPath
	socketDir, err := os.MkdirTemp("", "prabu-rpc-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketDir) })
	omoRPCSocketPath = func(string) string { return filepath.Join(socketDir, "rpc.sock") }
	t.Cleanup(func() { omoRPCSocketPath = realResolver })
	path := omoRPCSocketPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeOmoHost{listener: listener}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go host.serve(conn)
		}
	}()
	t.Cleanup(func() { listener.Close() })
	return host
}

func (h *fakeOmoHost) serve(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
	writer := bufio.NewWriter(conn)
	_ = scanner.Err()
	for scanner.Scan() {
		var env map[string]any
		if json.Unmarshal(scanner.Bytes(), &env) != nil {
			continue
		}
		h.received = append(h.received, env)
		id := env["id"]
		cmd := env["type"]
		switch cmd {
		case "set_client_info":
			writeLine(writer, map[string]any{"id": id, "type": "response", "command": "set_client_info", "success": true})
		case "open_session":
			writeLine(writer, map[string]any{"id": id, "type": "response", "command": "open_session", "success": true,
				"data": map[string]any{"sessionId": "fake-1"}})
		case "prompt":
			writeLine(writer, map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant",
				"content": []map[string]any{{"type": "text", "text": "TASK_DONE"}}}})
			writeLine(writer, map[string]any{"id": id, "type": "response", "command": "prompt", "success": true})
		case "extension_ui_response":
			writeLine(writer, map[string]any{"id": id, "type": "response", "command": "extension_ui_response", "success": true})
		default:
			writeLine(writer, map[string]any{"id": id, "type": "response", "command": cmd, "success": false, "error": "unknown command"})
		}
	}
}

func writeLine(writer *bufio.Writer, value map[string]any) {
	line, _ := json.Marshal(value)
	_, _ = writer.Write(append(line, '\n'))
	_ = writer.Flush()
}

func TestReplyIndicatesBlockedExecution_marksRefusalPhrasings(t *testing.T) {
	blocked := []string{
		"I can't run the command without `eval`/codemode; that is the only shell execution interface available here. No command was run.",
		"I could not start step 1 on `itopc`: the relay returned `no transport: the device service is not connected`.",
		"no command was executed, output omitted",
	}
	for _, reply := range blocked {
		if !replyIndicatesBlockedExecution(reply) {
			t.Errorf("reply should be marked executionBlocked: %q", reply)
		}
	}
	ok := []string{
		"",
		"TASK_DONE",
		"The tests pass. EXIT=0 on all three packages.",
		"I ran the command; exit code 0.",
	}
	for _, reply := range ok {
		if replyIndicatesBlockedExecution(reply) {
			t.Errorf("reply should not be marked executionBlocked: %q", reply)
		}
	}
}

func TestRunBridgeTask_fullTurnAgainstFakeHost(t *testing.T) {
	home := t.TempDir()
	startFakeOmoHost(t, home)

	result, err := runBridgeTask(t.Context(), home, "Run the tests")
	if err != nil {
		t.Fatalf("runBridgeTask: %v", err)
	}
	if result.SessionID != "fake-1" {
		t.Fatalf("session id = %q", result.SessionID)
	}
	if result.Reply != "TASK_DONE" {
		t.Fatalf("reply = %q", result.Reply)
	}
	if !strings.HasPrefix(result.SessionPath, paths.OMOBridgeSessionDir(home)) {
		t.Fatalf("session path out of scope: %s", result.SessionPath)
	}
}

func TestRunBridgeAnswer_roundTripAgainstFakeHost(t *testing.T) {
	home := t.TempDir()
	host := startFakeOmoHost(t, home)

	_, err := runBridgeAnswer(t.Context(), home, "q-1", "yes, proceed")
	if err != nil {
		t.Fatalf("runBridgeAnswer: %v", err)
	}
	var saw bool
	for _, env := range host.received {
		if env["type"] == "extension_ui_response" && env["uiRequestId"] == "q-1" {
			saw = true
		}
	}
	if !saw {
		t.Fatal("extension_ui_response was not sent with the question id")
	}
}
