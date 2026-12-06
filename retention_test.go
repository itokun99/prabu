package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itokun99/prabu/internal/paths"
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

	unit, timer := paths.RetentionUnitPath(cli.home), paths.RetentionTimerPath(cli.home)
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
	retentionTimer := paths.RetentionTimerPath(cli.home)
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
	unit, timer := paths.RetentionUnitPath(cli.home), paths.RetentionTimerPath(cli.home)
	for _, path := range []string{unit, timer} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("retention unit remains after uninstall: %s (%v)", path, err)
		}
	}
}
