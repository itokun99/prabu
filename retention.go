package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// retentionMaxAge is how long a delegated OMO session file may sit unused
// before prabu prunes it. Sessions under the Telegram delegation directory
// are the only thing this pruning ever touches.
const retentionMaxAge = 30 * 24 * time.Hour

// retentionCutoffEnv lets tests move the retention horizon without waiting
// thirty real days.
const retentionCutoffEnv = "PRABU_RETENTION_CUTOFF"

// omoBridgeSessionDir is the OMO session directory the v2 bridge writes
// per-task session files into (see writeBridgeAgentInstructions). It is
// the ONLY directory the retention pass ever scans or deletes from.
func omoBridgeSessionDir2(home string) string {
	return filepath.Join(home, ".omo", "agent", "sessions", "prabu-v2")
}

// retentionPaths returns every file prabu owns outside the prabu-v2
// session directory: the systemd user unit and timer installed by setup.
func retentionUnitPaths(home string) (unit string, timer string) {
	directory := filepath.Join(home, ".config", "systemd", "user")
	return filepath.Join(directory, "prabu-retention.service"),
		filepath.Join(directory, "prabu-retention.timer")
}

// installRetentionTimer writes the retention unit/timer pair, reloads
// systemd, and enables the timer. The unit's ExecStart needs this prabu
// binary's own absolute path (prabu is not on the service's PATH).
func installRetentionTimer(ctx context.Context, home string, runner commandRunner) error {
	prabuPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the prabu executable: %w", err)
	}
	prabuPath, err = filepath.EvalSymlinks(prabuPath)
	if err != nil {
		return fmt.Errorf("resolve the prabu executable path: %w", err)
	}
	if err := writeRetentionTimer(home, prabuPath); err != nil {
		return err
	}
	for _, step := range []struct {
		operation string
		args      []string
	}{
		{operation: "reload user systemd configuration", args: []string{"--user", "daemon-reload"}},
		{operation: "enable prabu retention timer", args: []string{"--user", "enable", "prabu-retention.timer"}},
	} {
		if err := runner.run(ctx, commandSpec{
			operation: step.operation,
			program:   "systemctl",
			args:      step.args,
		}); err != nil {
			return err
		}
	}
	return nil
}

// installOMOHostService writes and enables the systemd user unit that
// keeps the OMO RPC host alive for bridge delegation.
func installOMOHostService(ctx context.Context, home, omoPath string, runner commandRunner) error {
	path := filepath.Join(home, ".config", "systemd", "user", omoHostUnitName)
	content := omoHostUnitContent(omoPath)
	if existing, err := os.ReadFile(path); err == nil {
		if !strings.Contains(string(existing), managedMarker) {
			return fmt.Errorf("refusing to overwrite unmanaged systemd unit %s", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read systemd unit %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create systemd user directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write systemd unit %s: %w", path, err)
	}
	for _, step := range []struct {
		operation string
		args      []string
	}{
		{operation: "reload user systemd configuration", args: []string{"--user", "daemon-reload"}},
		{operation: "enable OMO RPC host service", args: []string{"--user", "enable", "--now", omoHostUnitName}},
	} {
		if err := runner.run(ctx, commandSpec{
			operation: step.operation,
			program:   "systemctl",
			args:      step.args,
		}); err != nil {
			return err
		}
	}
	return nil
}

// registerBridgeConfig applies the MCP server registration patch through
// zeroclaw config patch so the bridge tools reach the prabu agent.
func registerBridgeConfig(ctx context.Context, home, prabuPath, zeroClaw string, runner commandRunner) error {
	patch, err := json.Marshal(bridgeConfigPatchOperations(home, prabuPath))
	if err != nil {
		return fmt.Errorf("encode bridge config patch: %w", err)
	}
	return runner.run(ctx, commandSpec{
		operation: "register prabu bridge MCP server",
		program:   zeroClaw,
		args:      []string{"config", "patch", "-"},
		stdin:     bytes.NewReader(patch),
		quiet:     true,
	})
}

// writeBridgeAgentInstructions replaces the managed SOUL.md block with the
// v2 assistant-profile delegation contract.
func writeBridgeAgentInstructions(home string) error {
	path := filepath.Join(home, agentWorkspace, "SOUL.md")
	start := "<!-- prabu:omo-delegation:start -->"
	end := "<!-- prabu:omo-delegation:end -->"
	return upsertManagedBlock(path, start, end, bridgeSOULBlock(home))
}

// pruneStaleSessions removes session files under sessionDir that have not
// been modified within retentionMaxAge. It returns the pruned paths. The
// directory itself, sibling directories, and anything prabu does not
// recognize as a session artifact are never touched. A missing directory is
// a no-op: retention is idempotent and safe on a fresh host.
func pruneStaleSessions(sessionDir string, now time.Time) ([]string, error) {
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan OMO session directory %s: %w", sessionDir, err)
	}
	cutoff := now.Add(-retentionMaxAge)
	var pruned []string
	var failures []error
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			failures = append(failures, fmt.Errorf("inspect %s: %w", entry.Name(), err))
			continue
		}
		if !retentionPruneable(info) || info.ModTime().After(cutoff) {
			continue
		}
		path := filepath.Join(sessionDir, entry.Name())
		if err := os.RemoveAll(path); err != nil {
			failures = append(failures, fmt.Errorf("prune %s: %w", path, err))
			continue
		}
		pruned = append(pruned, path)
	}
	return pruned, errors.Join(failures...)
}

// retentionPruneable reports whether an entry inside the session directory
// is a session artifact: the per-session .jsonl transcripts, their sibling
// -artifacts directories, and OMO's session index files. Anything else
// (for example an unknown file a user dropped in) is left alone.
func retentionPruneable(info fs.FileInfo) bool {
	name := info.Name()
	switch {
	case info.IsDir():
		return strings.HasSuffix(name, "-artifacts")
	case strings.HasSuffix(name, ".jsonl"):
		return true
	case name == ".session-summaries.index":
		return true
	default:
		return false
	}
}

// runPrune implements `prabu prune-sessions`: scan the delegated OMO
// Telegram session directory once, delete stale artifacts, and report.
// It is safe to run concurrently with an active delegation: OMO holds a
// lock on its active session files, so at worst a stale file fails to
// delete and is reported in the error.
func runPrune(ctx context.Context, args []string, streams cliStreams) error {
	flags := newFlagSet("prune-sessions", streams)
	flags.SetOutput(streams.err)
	var home string
	flags.StringVar(&home, "home", "", "home directory holding the OMO sessions")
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
	now := time.Now()
	if cutoff := strings.TrimSpace(os.Getenv(retentionCutoffEnv)); cutoff != "" {
		parsed, err := time.Parse(time.RFC3339, cutoff)
		if err != nil {
			return fmt.Errorf("parse %s: %w", retentionCutoffEnv, err)
		}
		now = parsed
	}
	sessionDir := omoBridgeSessionDir2(home)
	pruned, err := pruneStaleSessions(sessionDir, now)
	for _, path := range pruned {
		fmt.Fprintf(streams.out, "pruned %s\n", path)
	}
	if err != nil {
		return fmt.Errorf("prune stale OMO sessions: %w", err)
	}
	if len(pruned) == 0 {
		fmt.Fprintf(streams.out, "No OMO sessions older than %s in %s.\n", retentionMaxAge, sessionDir)
	}
	return nil
}

// writeRetentionTimer installs the systemd user unit and timer that run
// the retention pass daily. The unit invokes prabu by absolute path
// resolved at setup time.
func writeRetentionTimer(home, prabuPath string) error {
	unit, timer := retentionUnitPaths(home)
	unitContent := strings.Join([]string{
		managedMarker,
		"[Unit]",
		"Description=Prabu: prune stale delegated OMO Telegram sessions",
		"",
		"[Service]",
		"Type=oneshot",
		"ExecStart=" + prabuPath + " prune-sessions",
		"",
	}, "\n")
	timerContent := strings.Join([]string{
		managedMarker,
		"[Unit]",
		"Description=Prabu: daily retention timer for delegated OMO sessions",
		"",
		"[Timer]",
		"OnCalendar=daily",
		"Persistent=true",
		"Unit=prabu-retention.service",
		"",
		"[Install]",
		"WantedBy=timers.target",
		"",
	}, "\n")
	for path, content := range map[string]string{unit: unitContent, timer: timerContent} {
		if existing, err := os.ReadFile(path); err == nil {
			if !strings.Contains(string(existing), managedMarker) {
				return fmt.Errorf("refusing to overwrite unmanaged systemd unit %s", path)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read systemd unit %s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("create systemd user directory: %w", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return fmt.Errorf("write systemd unit %s: %w", path, err)
		}
	}
	return nil
}

// removeRetentionTimer deletes the prabu-owned retention unit and timer
// during uninstall. Unmanaged files (no marker) are left alone.
func removeRetentionTimer(home string) error {
	unit, timer := retentionUnitPaths(home)
	for _, path := range []string{unit, timer} {
		content, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read retention unit %s: %w", path, err)
		}
		if !strings.Contains(string(content), managedMarker) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove retention unit %s: %w", path, err)
		}
	}
	return nil
}
