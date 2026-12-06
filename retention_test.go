package main

import (
	"github.com/itokun99/prabu/internal/paths"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSessionFile(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	writeTestFile(t, path, []byte("session\n"), 0o600)
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatalf("stamp %s: %v", path, err)
	}
}

func TestPruneStaleSessions_prunesOldArtifactsAndKeepsFresh(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	stale := now.Add(-31 * 24 * time.Hour)
	fresh := now.Add(-time.Hour)

	writeSessionFile(t, filepath.Join(dir, "old.jsonl"), stale)
	if err := os.MkdirAll(filepath.Join(dir, "old-artifacts"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, filepath.Join(dir, "old-artifacts", "tool.json"), stale)
	if err := os.Chtimes(filepath.Join(dir, "old-artifacts"), stale, stale); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, filepath.Join(dir, "new.jsonl"), fresh)
	writeSessionFile(t, filepath.Join(dir, ".session-summaries.index"), fresh)

	pruned, err := pruneStaleSessions(dir, now)
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if len(pruned) != 2 {
		t.Fatalf("expected old.jsonl and old-artifacts pruned, got %v", pruned)
	}
	for _, path := range []string{filepath.Join(dir, "old.jsonl"), filepath.Join(dir, "old-artifacts")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("stale artifact not pruned: %s (%v)", path, err)
		}
	}
	for _, path := range []string{filepath.Join(dir, "new.jsonl"), filepath.Join(dir, ".session-summaries.index")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("fresh artifact must survive: %s (%v)", path, err)
		}
	}
}

func TestPruneStaleSessions_ignoresUnknownEntries(t *testing.T) {
	dir := t.TempDir()
	stale := time.Now().Add(-40 * 24 * time.Hour)
	writeSessionFile(t, filepath.Join(dir, "user-notes.txt"), stale)
	writeSessionFile(t, filepath.Join(dir, "random-dir"), stale)

	pruned, err := pruneStaleSessions(dir, time.Now())
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if len(pruned) != 0 {
		t.Fatalf("unknown entries must never be pruned, got %v", pruned)
	}
	if _, err := os.Stat(filepath.Join(dir, "user-notes.txt")); err != nil {
		t.Errorf("unknown file was removed: %v", err)
	}
}

func TestPruneStaleSessions_missingDirectoryIsNoOp(t *testing.T) {
	pruned, err := pruneStaleSessions(filepath.Join(t.TempDir(), "does-not-exist"), time.Now())
	if err != nil {
		t.Fatalf("missing session directory must be a no-op, got error: %v", err)
	}
	if len(pruned) != 0 {
		t.Fatalf("missing session directory must prune nothing, got %v", pruned)
	}
}

func TestPruneStaleSessions_reportsUnremovableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based pruning failure is not observable as root")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "prabu-v2")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-40 * 24 * time.Hour)
	writeSessionFile(t, filepath.Join(dir, "locked.jsonl"), stale)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	pruned, err := pruneStaleSessions(dir, time.Now())
	if len(pruned) != 0 {
		t.Fatalf("locked file must not be reported pruned, got %v", pruned)
	}
	if err == nil || !strings.Contains(err.Error(), "locked.jsonl") {
		t.Fatalf("prune must report the failed deletion, got: %v", err)
	}
}

func TestPruneSessions_scopesToPrabuV2Directory(t *testing.T) {
	cli := newPrabuCLI(t)
	sessionDir := paths.OMOBridgeSessionDir(cli.home)
	sibling := filepath.Join(filepath.Dir(sessionDir), "pc-main")
	for _, path := range []string{
		filepath.Join(sessionDir, "stale.jsonl"),
		filepath.Join(sibling, "stale.jsonl"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		writeSessionFile(t, path, time.Now().Add(-45*24*time.Hour))
	}

	output, err := cli.run(t, prabuInvocation{
		args: []string{"prune-sessions", "--home", cli.home},
	})
	if err != nil {
		t.Fatalf("prabu prune-sessions failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "stale.jsonl") {
		t.Fatalf("prune output must name the pruned file:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "stale.jsonl")); !os.IsNotExist(err) {
		t.Error("stale session in prabu-v2 survived the prune")
	}
	if _, err := os.Stat(filepath.Join(sibling, "stale.jsonl")); err != nil {
		t.Errorf("session outside prabu-v2 must be untouched: %v", err)
	}
}

func TestPruneSessions_reportsNothingToPrune(t *testing.T) {
	cli := newPrabuCLI(t)
	output, err := cli.run(t, prabuInvocation{
		args: []string{"prune-sessions", "--home", cli.home},
	})
	if err != nil {
		t.Fatalf("prabu prune-sessions on a fresh host failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "No OMO sessions older than") {
		t.Fatalf("prune should report the empty result:\n%s", output)
	}
}

func TestSetup_installsRetentionTimer(t *testing.T) {
	cli := newPrabuCLI(t)
	output, err := cli.run(t, prabuInvocation{
		token: "test-token",
		args: []string{
			"setup",
			"--home", cli.home,
			"--provider", "ollama",
			"--model", "llama3.1",
			"--yes",
		},
	})
	if err != nil {
		t.Fatalf("prabu setup failed: %v\n%s", err, output)
	}

	unit, timer := retentionUnitPaths(cli.home)
	unitContent := readTestFile(t, unit)
	if !strings.Contains(string(unitContent), paths.ManagedMarker) {
		t.Errorf("retention unit missing managed marker:\n%s", unitContent)
	}
	if !strings.Contains(string(unitContent), "prune-sessions") {
		t.Errorf("retention unit must run prune-sessions:\n%s", unitContent)
	}
	timerContent := readTestFile(t, timer)
	for _, want := range []string{"OnCalendar=daily", "Persistent=true", "Unit=prabu-retention.service"} {
		if !strings.Contains(string(timerContent), want) {
			t.Errorf("retention timer missing %q:\n%s", want, timerContent)
		}
	}
	calls := string(readTestFile(t, cli.callLog))
	for _, want := range []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable prabu-retention.timer",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("setup must run %q, call log:\n%s", want, calls)
		}
	}
}

func TestDoctor_requiresActiveRetentionTimer(t *testing.T) {
	cli := newPrabuCLI(t)
	cli.installLifecycleState(t)
	_, retentionTimer := retentionUnitPaths(cli.home)
	if err := os.Remove(retentionTimer); err != nil {
		t.Fatal(err)
	}

	output, err := cli.run(t, prabuInvocation{
		args: []string{"doctor", "--home", cli.home},
	})
	if err == nil {
		t.Fatalf("doctor accepted a missing retention timer:\n%s", output)
	}
	if !strings.Contains(output, "retention") {
		t.Fatalf("doctor must name the retention problem:\n%s", output)
	}
}

func TestUninstall_removesRetentionTimer(t *testing.T) {
	cli := newPrabuCLI(t)
	cli.installLifecycleState(t)

	output, err := cli.run(t, prabuInvocation{
		args: []string{"uninstall", "--home", cli.home, "--yes"},
	})
	if err != nil {
		t.Fatalf("prabu uninstall failed: %v\n%s", err, output)
	}
	unit, timer := retentionUnitPaths(cli.home)
	for _, path := range []string{unit, timer} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("retention unit remains after uninstall: %s (%v)", path, err)
		}
	}
}

func TestRetentionTimer_refusesToOverwriteUnmanagedUnit(t *testing.T) {
	home := t.TempDir()
	unit, _ := retentionUnitPaths(home)
	if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, unit, []byte("[Unit]\nDescription=user-owned\n"), 0o600)
	if err := writeRetentionTimer(home, "/usr/local/bin/prabu"); err == nil {
		t.Fatal("writeRetentionTimer must refuse to overwrite an unmanaged unit")
	}
}
