package systemd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/itokun99/prabu/internal/paths"
)

// InstallRetentionTimer writes the retention unit/timer pair, reloads
// systemd, and enables the timer. The unit's ExecStart needs the prabu
// binary's own absolute path (prabu is not on the service's PATH).
func InstallRetentionTimer(ctx context.Context, home string, runner Runner) error {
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
		{operation: "enable prabu retention timer", args: []string{"--user", "enable", paths.RetentionTimerName}},
	} {
		if err := runner.Run(ctx, Command{
			Operation: step.operation,
			Program:   "systemctl",
			Args:      step.args,
		}); err != nil {
			return err
		}
	}
	return nil
}

// InstallOMOHostService writes and enables the systemd user unit that
// keeps the OMO RPC host alive for bridge delegation. A managed unit is
// rewritten on every run so an existing host picks up the persistent
// lifecycle instead of keeping OMO's transient default.
func InstallOMOHostService(ctx context.Context, home, omoPath, unitContent string, runner Runner) error {
	if err := writeManagedUnit(paths.OMOHostUnitPath(home), unitContent); err != nil {
		return err
	}
	for _, step := range []struct {
		operation string
		args      []string
	}{
		{operation: "reload user systemd configuration", args: []string{"--user", "daemon-reload"}},
		{operation: "enable OMO RPC host service", args: []string{"--user", "enable", "--now", paths.OMOHostUnitName}},
		{operation: "restart OMO RPC host service after unit refresh", args: []string{"--user", "restart", paths.OMOHostUnitName}},
	} {
		if err := runner.Run(ctx, Command{
			Operation: step.operation,
			Program:   "systemctl",
			Args:      step.args,
		}); err != nil {
			return err
		}
	}
	return nil
}

// writeManagedUnit replaces a prabu-owned unit file. An unmanaged file is
// never touched.
func writeManagedUnit(path, content string) error {
	if existing, err := os.ReadFile(path); err == nil {
		if !strings.Contains(string(existing), paths.ManagedMarker) {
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
	return nil
}

// WriteServicePathDropIn writes the ZeroClaw service PATH override,
// appending each executable's directory to the managed PATH entries.
func WriteServicePathDropIn(home string, executables ...string) error {
	directory := filepath.Dir(paths.ZeroclawServiceDropIn(home))
	path := paths.ZeroclawServiceDropIn(home)
	pathEntries := []string{"%h/.local/bin", "%h/.cargo/bin", "/usr/local/bin", "/usr/bin", "/bin"}
	seen := map[string]bool{
		filepath.Join(home, paths.OMOBinDir):      true,
		filepath.Join(home, paths.ZeroclawBinDir): true,
		"/usr/local/bin":                          true,
		"/usr/bin":                                true,
		"/bin":                                    true,
	}
	for _, executablePath := range executables {
		executableDirectory := filepath.Dir(executablePath)
		if seen[executableDirectory] {
			continue
		}
		if strings.ContainsAny(executableDirectory, ":\r\n") {
			return fmt.Errorf("cannot add executable directory %q to the systemd PATH", executableDirectory)
		}
		seen[executableDirectory] = true
		escapedDirectory := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(executableDirectory)
		pathEntries = append(pathEntries, escapedDirectory)
	}
	content := strings.Join([]string{
		paths.ManagedMarker,
		"[Service]",
		`Environment="PATH=` + strings.Join(pathEntries, ":") + `"`,
		"",
	}, "\n")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create ZeroClaw service override directory: %w", err)
	}
	if existing, err := os.ReadFile(path); err == nil && !strings.Contains(string(existing), paths.ManagedMarker) {
		return fmt.Errorf("refusing to overwrite unmanaged ZeroClaw service override %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read ZeroClaw service override %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write ZeroClaw service override %s: %w", path, err)
	}
	return nil
}

// writeRetentionTimer installs the systemd user unit and timer that run
// the retention pass daily. The unit invokes prabu by absolute path
// resolved at setup time.
func writeRetentionTimer(home, prabuPath string) error {
	unit := paths.RetentionUnitPath(home)
	timer := paths.RetentionTimerPath(home)
	unitContent := strings.Join([]string{
		paths.ManagedMarker,
		"[Unit]",
		"Description=Prabu: prune stale delegated OMO Telegram sessions",
		"",
		"[Service]",
		"Type=oneshot",
		"ExecStart=" + prabuPath + " prune-sessions",
		"",
	}, "\n")
	timerContent := strings.Join([]string{
		paths.ManagedMarker,
		"[Unit]",
		"Description=Prabu: daily retention timer for delegated OMO sessions",
		"",
		"[Timer]",
		"OnCalendar=daily",
		"Persistent=true",
		"Unit=" + paths.RetentionUnitName,
		"",
		"[Install]",
		"WantedBy=timers.target",
		"",
	}, "\n")
	for path, content := range map[string]string{unit: unitContent, timer: timerContent} {
		if existing, err := os.ReadFile(path); err == nil {
			if !strings.Contains(string(existing), paths.ManagedMarker) {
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

// RemoveRetentionTimer deletes the prabu-owned retention unit and timer
// during uninstall. Unmanaged files (no marker) are left alone.
func RemoveRetentionTimer(home string) error {
	unit := paths.RetentionUnitPath(home)
	timer := paths.RetentionTimerPath(home)
	for _, path := range []string{unit, timer} {
		content, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read retention unit %s: %w", path, err)
		}
		if !strings.Contains(string(content), paths.ManagedMarker) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove retention unit %s: %w", path, err)
		}
	}
	return nil
}

// RemoveOMOHostUnit deletes the prabu-owned OMO RPC host unit. Unmanaged
// files (no marker) are left alone.
func RemoveOMOHostUnit(home string) error {
	path := paths.OMOHostUnitPath(home)
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read OMO host unit %s: %w", path, err)
	}
	if !strings.Contains(string(content), paths.ManagedMarker) {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove OMO host unit %s: %w", path, err)
	}
	return nil
}

// RemoveServicePathDropIn deletes the prabu-owned ZeroClaw service PATH
// override. Unmanaged files (no marker) are left alone.
func RemoveServicePathDropIn(home string) error {
	path := paths.ZeroclawServiceDropIn(home)
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read ZeroClaw service override: %w", err)
	}
	if !strings.Contains(string(content), paths.ManagedMarker) {
		return nil
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove Prabu ZeroClaw service override: %w", err)
	}
	return nil
}
