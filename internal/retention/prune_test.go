package retention

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSessionFile(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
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

	pruned, err := PruneStaleSessions(dir, now)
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

	pruned, err := PruneStaleSessions(dir, time.Now())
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
	pruned, err := PruneStaleSessions(filepath.Join(t.TempDir(), "does-not-exist"), time.Now())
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

	pruned, err := PruneStaleSessions(dir, time.Now())
	if len(pruned) != 0 {
		t.Fatalf("locked file must not be reported pruned, got %v", pruned)
	}
	if err == nil || !strings.Contains(err.Error(), "locked.jsonl") {
		t.Fatalf("prune must report the failed deletion, got: %v", err)
	}
}
