package zeroclawconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/itokun99/prabu/internal/bridge"
	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/systemd"
)

const (
	telegramAlias     = "telegram.prabu"
	secretConfigPath  = "channels.telegram.prabu.bot_token"
	channelEnablePath = "channels.telegram.prabu.enabled"
)

type Config struct {
	Provider    string
	Model       string
	BotToken    string
	ProviderKey string
}

type patchOperation struct {
	Operation string          `json:"op"`
	Path      string          `json:"path"`
	Value     json.RawMessage `json:"value"`
}

func Seed(config Config, home string) ([]byte, error) {
	model, err := json.Marshal(config.Model)
	if err != nil {
		return nil, fmt.Errorf("quote model name: %w", err)
	}
	content := fmt.Sprintf(`schema_version = 4

[providers.models.%s.prabu]
model = %s
context_window = 1000000
fallback_models = ["glm-5.3", "gemini-3.8-flash"]

[risk_profiles.prabu]
level = "supervised"
workspace_only = false
allowed_commands = ["omo"]
auto_approve = []
always_ask = []
allowed_roots = [%q, %q, %q, %q, %q]
forbidden_paths = ["/etc", "/root", "/usr", "/bin", "/sbin", "/lib", "/opt", "/boot", "/dev", "/proc", "/sys", "/var", "/tmp", "~/.ssh", "~/.gnupg", "~/.aws", "~/.config"]

[agents.prabu]
model_provider = "%s.prabu"
risk_profile = "prabu"
channels = ["telegram.prabu"]

[channels]
model_fallback_notice = "redacted"

[channels.telegram.prabu]
enabled = false
mention_only = true
per_user_session = true

[tools]
optional = []

[shell_tool]
timeout_secs = 1800
`, config.Provider, model,
		filepath.Join(home, ".omo"),
		filepath.Join(home, ".zeroclaw"),
		filepath.Join(home, ".local"),
		filepath.Join(home, ".cargo"),
		filepath.Join(home, paths.ZeroclawWorkspace),
		config.Provider)
	return []byte(content), nil
}

func Patch(config Config, home string) ([]byte, error) {
	operations := make([]patchOperation, 0, 16)
	if err := appendConfigPatch(&operations, "providers.models."+config.Provider+".prabu.model", config.Model); err != nil {
		return nil, err
	}
	if config.ProviderKey != "" {
		if err := appendConfigPatch(&operations, "providers.models."+config.Provider+".prabu.api_key", config.ProviderKey); err != nil {
			return nil, err
		}
	}
	values := []patchOperation{
		{Operation: "add", Path: "/risk_profiles/prabu/level", Value: json.RawMessage(`"supervised"`)},
		{Operation: "add", Path: "/risk_profiles/prabu/workspace_only", Value: json.RawMessage("false")},
		{Operation: "add", Path: "/risk_profiles/prabu/allowed_commands", Value: json.RawMessage(`["omo"]`)},
		{Operation: "add", Path: "/risk_profiles/prabu/auto_approve", Value: json.RawMessage("[]")},
		{Operation: "add", Path: "/risk_profiles/prabu/always_ask", Value: json.RawMessage("[]")},
		{Operation: "add", Path: "/risk_profiles/prabu/allowed_roots", Value: json.RawMessage(homeRootsJSON(home))},
		{Operation: "add", Path: "/risk_profiles/prabu/forbidden_paths", Value: json.RawMessage(`["/etc", "/root", "/usr", "/bin", "/sbin", "/lib", "/opt", "/boot", "/dev", "/proc", "/sys", "/var", "/tmp", "~/.ssh", "~/.gnupg", "~/.aws", "~/.config"]`)},
		{Operation: "add", Path: "/channels/telegram/prabu/mention_only", Value: json.RawMessage("true")},
		{Operation: "add", Path: "/channels/telegram/prabu/per_user_session", Value: json.RawMessage("true")},
		{Operation: "add", Path: "/tools/optional", Value: json.RawMessage("[]")},
		{Operation: "add", Path: "/shell_tool/timeout_secs", Value: json.RawMessage("1800")},
		{Operation: "add", Path: "/providers/models/custom/prabu/timeout_secs", Value: json.RawMessage("600")},
		{Operation: "add", Path: "/providers/models/custom/prabu/context_window", Value: json.RawMessage("1000000")},
		{Operation: "add", Path: "/providers/models/custom/prabu/fallback_models", Value: json.RawMessage(`["glm-5.3", "gemini-3.8-flash"]`)},
		{Operation: "add", Path: "/channels/model_fallback_notice", Value: json.RawMessage(`"redacted"`)},
	}
	operations = append(operations, values...)
	agentValues := []struct {
		path  string
		value string
	}{
		{path: "agents.prabu.model_provider", value: config.Provider + ".prabu"},
		{path: "agents.prabu.risk_profile", value: "prabu"},
	}
	for _, entry := range agentValues {
		if err := appendConfigPatch(&operations, entry.path, entry.value); err != nil {
			return nil, err
		}
	}
	if err := appendConfigPatch(&operations, "agents.prabu.channels", []string{telegramAlias}); err != nil {
		return nil, err
	}
	if config.BotToken != "" {
		if err := appendConfigPatch(&operations, secretConfigPath, config.BotToken); err != nil {
			return nil, err
		}
		if err := appendConfigPatch(&operations, channelEnablePath, true); err != nil {
			return nil, err
		}
	}
	return json.Marshal(operations)
}

func homeRootsJSON(home string) string {
	roots := []string{
		filepath.Join(home, ".omo"),
		filepath.Join(home, ".zeroclaw"),
		filepath.Join(home, ".local"),
		filepath.Join(home, ".cargo"),
		filepath.Join(home, paths.ZeroclawWorkspace),
	}
	encoded, err := json.Marshal(roots)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func appendConfigPatch[T any](operations *[]patchOperation, path string, value T) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode ZeroClaw config patch value: %w", err)
	}
	*operations = append(*operations, patchOperation{
		Operation: "add",
		Path:      "/" + strings.ReplaceAll(path, ".", "/"),
		Value:     encoded,
	})
	return nil
}

func WriteConfigSeed(path string, config Config, home string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect ZeroClaw config %s: %w", path, err)
	}
	content, err := Seed(config, home)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create ZeroClaw config directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create ZeroClaw config %s: %w", path, err)
	}
	writeErr := func() (writeErr error) {
		defer func() {
			writeErr = errors.Join(writeErr, file.Close())
		}()
		if _, err := file.Write(content); err != nil {
			return fmt.Errorf("write ZeroClaw config %s: %w", path, err)
		}
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync ZeroClaw config %s: %w", path, err)
		}
		return nil
	}()
	if writeErr != nil {
		removeErr := os.Remove(path)
		if removeErr != nil {
			return errors.Join(writeErr, fmt.Errorf("remove partial ZeroClaw config: %w", removeErr))
		}
		return writeErr
	}
	return nil
}

func upsertManagedBlock(path, start, end, block string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create ZeroClaw agent workspace: %w", err)
	}
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read ZeroClaw agent instructions %s: %w", path, err)
	}
	text := string(current)
	startIndex := strings.Index(text, start)
	if startIndex >= 0 {
		endIndex := strings.Index(text[startIndex:], end)
		if endIndex < 0 {
			return fmt.Errorf("managed OMO instruction block in %s has no end marker", path)
		}
		endIndex += startIndex + len(end)
		text = text[:startIndex] + block + text[endIndex:]
	} else if text == "" {
		text = block + "\n"
	} else {
		text = strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write ZeroClaw agent instructions %s: %w", path, err)
	}
	return nil
}

// WriteBridgeAgentInstructions replaces the managed SOUL.md block with
// the v2 assistant-profile delegation contract.
func WriteBridgeAgentInstructions(home string) error {
	path := filepath.Join(home, paths.ZeroclawWorkspace, "SOUL.md")
	start := "<!-- prabu:omo-delegation:start -->"
	end := "<!-- prabu:omo-delegation:end -->"
	return upsertManagedBlock(path, start, end, bridge.BridgeSOULBlock(home))
}

// RegisterBridgeConfig applies the MCP server registration patch through
// zeroclaw config patch so the bridge tools reach the prabu agent.
func RegisterBridgeConfig(ctx context.Context, home, prabuPath, zeroClaw string, runner systemd.Runner) error {
	patch, err := json.Marshal(bridge.BridgeConfigPatchOperations(home, prabuPath))
	if err != nil {
		return fmt.Errorf("encode bridge config patch: %w", err)
	}
	return runner.Run(ctx, systemd.Command{
		Operation: "register prabu bridge MCP server",
		Program:   zeroClaw,
		Args:      []string{"config", "patch", "-"},
		Stdin:     bytes.NewReader(patch),
		Quiet:     true,
	})
}
