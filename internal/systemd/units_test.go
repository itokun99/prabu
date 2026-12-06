package systemd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/itokun99/prabu/internal/paths"
)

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
