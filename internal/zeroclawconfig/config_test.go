package zeroclawconfig

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itokun99/prabu/internal/bridge"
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

func TestConfigSeedEmitsFallbackChainAndNoProbingGuidance(t *testing.T) {
	seed, err := Seed(Config{Provider: "custom", Model: "auto-vip"}, "/home/ito")
	if err != nil {
		t.Fatalf("Seed: %v", err)
	}
	for _, want := range []string{
		`fallback_models = ["glm-5.3", "gemini-3.8-flash"]`,
		`model_fallback_notice = "redacted"`,
	} {
		if !strings.Contains(string(seed), want) {
			t.Errorf("seed must contain %q:\n%s", want, seed)
		}
	}

	patch, err := Patch(Config{Provider: "custom", Model: "auto-vip"}, "/home/ito")
	if err != nil {
		t.Fatalf("Patch: %v", err)
	}
	for _, want := range []string{
		`"path":"/providers/models/custom/prabu/fallback_models"`,
		`"path":"/channels/model_fallback_notice"`,
	} {
		if !strings.Contains(string(patch), want) {
			t.Errorf("patch must carry %q:\n%s", want, patch)
		}
	}
}

func TestBridgeSOULBlock_forbidsProbingAndDelegatesImmediately(t *testing.T) {
	block := bridge.BridgeSOULBlock("/home/ito")
	for _, want := range []string{
		"## Shell diblokir? Jangan probing, langsung delegasikan (WAJIB)",
		"JANGAN mencoba mengakalinya dengan tool file lain",
		"Satu percobaan delegasi, lalu laporkan hasilnya.",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("SOUL block must contain %q:\n%s", want, block)
		}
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
