package zeroclawconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigPatchTokenRouting(t *testing.T) {
	patch, err := Patch(Config{Provider: "ollama", Model: "llama3.1", BotToken: "test-token"}, "/home/ito")
	if err != nil {
		t.Fatalf("configPatch: %v", err)
	}
	var operations []patchOperation
	if err = json.Unmarshal(patch, &operations); err != nil {
		t.Fatalf("unmarshal patch: %v", err)
	}
	foundToken, foundEnabled := false, false
	for _, op := range operations {
		if op.Path == "/channels/telegram/prabu/bot_token" {
			foundToken = true
			var value string
			if err = json.Unmarshal(op.Value, &value); err != nil || value != "test-token" {
				t.Fatalf("bot_token op = %s, want string test-token", op.Value)
			}
		}
		if op.Path == "/channels/telegram/prabu/enabled" {
			foundEnabled = true
		}
	}
	if !foundToken || !foundEnabled {
		t.Fatalf("token patch missing: token=%v enabled=%v", foundToken, foundEnabled)
	}

	patch, err = Patch(Config{Provider: "ollama", Model: "llama3.1"}, "/home/ito")
	if err != nil {
		t.Fatalf("configPatch without token: %v", err)
	}
	if strings.Contains(string(patch), "test-token") || strings.Contains(string(patch), "/channels/telegram/prabu/bot_token") {
		t.Fatal("patch without token must not carry token material")
	}
}

func TestConfigPatchGuardrails(t *testing.T) {
	patch, err := Patch(Config{Provider: "ollama", Model: "llama3.1"}, "/home/ito")
	if err != nil {
		t.Fatalf("configPatch: %v", err)
	}
	if !strings.Contains(string(patch), "/home") {
		t.Errorf("patch allowed_roots must include home subpath: %s", patch)
	}
	if !strings.Contains(string(patch), `"path":"/risk_profiles/prabu/workspace_only","value":false`) {
		t.Errorf("workspace_only must be false so OMO sessions are reachable: %s", patch)
	}
	if !strings.Contains(string(patch), `/usr"`) || strings.Contains(string(patch), `"/home"`) {
		t.Errorf("forbidden_paths must not list /home: %s", patch)
	}
	if !strings.Contains(string(patch), `"value":600`) {
		t.Errorf("provider timeout must be 600s: %s", patch)
	}
}
