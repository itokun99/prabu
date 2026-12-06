package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/itokun99/prabu/internal/bridge"
	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/systemd"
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

// paths.OMOBridgeSessionDir is the OMO session directory the v2 bridge writes
// per-task session files into (see writeBridgeAgentInstructions). It is
// the ONLY directory the retention pass ever scans or deletes from.
// retentionPaths returns every file prabu owns outside the prabu-v2
// session directory: the systemd user unit and timer installed by setup.
func retentionUnitPaths(home string) (unit string, timer string) {
	return paths.RetentionUnitPath(home), paths.RetentionTimerPath(home)
}

// registerBridgeConfig applies the MCP server registration patch through
// zeroclaw config patch so the bridge tools reach the prabu agent.
func registerBridgeConfig(ctx context.Context, home, prabuPath, zeroClaw string, runner systemd.Runner) error {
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

// writeBridgeAgentInstructions replaces the managed SOUL.md block with the
// v2 assistant-profile delegation contract.
func writeBridgeAgentInstructions(home string) error {
	path := filepath.Join(home, paths.ZeroclawWorkspace, "SOUL.md")
	start := "<!-- prabu:omo-delegation:start -->"
	end := "<!-- prabu:omo-delegation:end -->"
	return upsertManagedBlock(path, start, end, bridge.BridgeSOULBlock(home))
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
	sessionDir := paths.OMOBridgeSessionDir(home)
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
