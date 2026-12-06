package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/retention"
)

// paths.OMOBridgeSessionDir is the OMO session directory the v2 bridge writes
// per-task session files into (see zeroclawconfig.WriteBridgeAgentInstructions). It is
// the ONLY directory the retention pass ever scans or deletes from.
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
	if cutoff := strings.TrimSpace(os.Getenv(retention.CutoffEnv)); cutoff != "" {
		parsed, err := time.Parse(time.RFC3339, cutoff)
		if err != nil {
			return fmt.Errorf("parse %s: %w", retention.CutoffEnv, err)
		}
		now = parsed
	}
	sessionDir := paths.OMOBridgeSessionDir(home)
	pruned, err := retention.PruneStaleSessions(sessionDir, now)
	for _, path := range pruned {
		fmt.Fprintf(streams.out, "pruned %s\n", path)
	}
	if err != nil {
		return fmt.Errorf("prune stale OMO sessions: %w", err)
	}
	if len(pruned) == 0 {
		fmt.Fprintf(streams.out, "No OMO sessions older than %s in %s.\n", retention.MaxAge, sessionDir)
	}
	return nil
}
