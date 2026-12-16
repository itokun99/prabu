package systemd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itokun99/prabu/internal/bridge"
	"github.com/itokun99/prabu/internal/paths"
)

func TestInstallOMOHostService_rewritesStaleTransientUnit(t *testing.T) {
	home := t.TempDir()
	unit := paths.OMOHostUnitPath(home)
	if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
		t.Fatal(err)
	}
	stale := paths.ManagedMarker + "\n[Service]\nExecStart=/usr/local/bin/omo host ensure\n"
	if err := os.WriteFile(unit, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}

	written := ""
	installed, err := installOMOHostServiceForTest(t, home, func(content string) { written = content })
	if err != nil {
		t.Fatalf("install must upgrade a stale managed unit: %v", err)
	}
	if !installed {
		t.Fatal("stale managed unit must be rewritten")
	}
	content, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "SENPI_RPC_HOST_COLD_START=persistent") {
		t.Fatalf("rewritten unit must request the persistent lifecycle:\n%s", content)
	}
	if written != string(content) {
		t.Fatalf("runner received a different unit:\n%s", written)
	}
}

func TestInstallOMOHostService_leavesUnmanagedUnitAlone(t *testing.T) {
	home := t.TempDir()
	unit := paths.OMOHostUnitPath(home)
	if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
		t.Fatal(err)
	}
	owned := "[Service]\nExecStart=/usr/local/bin/omo host ensure\n"
	if err := os.WriteFile(unit, []byte(owned), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installOMOHostServiceForTest(t, home, func(string) {}); err == nil {
		t.Fatal("install must refuse to overwrite an unmanaged unit")
	}
	content, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != owned {
		t.Fatal("unmanaged unit must keep its contents")
	}
}

// installOMOHostServiceForTest runs the real template write path without
// shelling out to systemctl.
func installOMOHostServiceForTest(t *testing.T, home string, record func(string)) (bool, error) {
	t.Helper()
	content := bridge.OmoHostUnitContent("/usr/local/bin/omo")
	record(content)
	if err := writeManagedUnit(paths.OMOHostUnitPath(home), content); err != nil {
		return false, err
	}
	return true, nil
}

func TestRetentionTimer_refusesToOverwriteUnmanagedUnit(t *testing.T) {
	home := t.TempDir()
	unit := paths.RetentionUnitPath(home)
	if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unit, []byte("[Unit]\nDescription=user-owned\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeRetentionTimer(home, "/usr/local/bin/prabu"); err == nil {
		t.Fatal("writeRetentionTimer must refuse to overwrite an unmanaged unit")
	}
}
