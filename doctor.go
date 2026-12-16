package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/systemd"
	"os"
	"path/filepath"
	"strings"
)

func runDoctor(ctx context.Context, args []string, streams cliStreams) error {
	options, help, err := parseLifecycleOptions(args, streams, lifecycleCommand{name: "doctor"})
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	home, err := resolveHome(options.home)
	if err != nil {
		return err
	}
	manifest, err := readInstallManifest(home)
	if err != nil {
		return err
	}
	runner := newCommandRunner(home, streams)
	var problems []string
	if !systemd.Executable(manifest.ZeroClawPath) {
		problems = append(problems, "ZeroClaw executable is missing")
	}
	if !systemd.Executable(manifest.OMOPath) {
		problems = append(problems, "OMO Native executable is missing")
	}
	config, err := os.ReadFile(paths.ZeroclawConfigPath(home))
	if err != nil {
		problems = append(problems, "ZeroClaw config is missing")
	} else {
		for _, required := range []string{
			"mention_only = true",
			"allowed_commands = [\"omo\"]",
			"auto_approve = []",
		} {
			if !strings.Contains(string(config), required) {
				problems = append(problems, "ZeroClaw config is missing "+required)
			}
		}
		if !strings.Contains(string(config), "prabu-bridge") {
			problems = append(problems, "prabu bridge MCP server is not registered")
		}
		if strings.Contains(string(config), "auto_approve = [\"shell\"]") {
			problems = append(problems, "ZeroClaw auto_approve must not include shell (every execution goes through OMO)")
		}
		if !strings.Contains(string(config), "context_window") {
			problems = append(problems, "ZeroClaw model context_window is not set (absent value falls back to a small default)")
		}
	}
	if !manifest.ServiceManaged {
		problems = append(problems, "ZeroClaw service is not managed by Prabu")
	}
	status, err := runner.Output(ctx, systemd.Command{
		Operation: "check ZeroClaw systemd service",
		Program:   "systemctl",
		Args:      []string{"--user", "is-active", "zeroclaw"},
	})
	if err != nil || strings.TrimSpace(string(status)) != "active" {
		problems = append(problems, "ZeroClaw systemd service is not active")
	}
	dropIn, err := os.ReadFile(paths.ZeroclawServiceDropIn(home))
	if err != nil || !strings.Contains(string(dropIn), paths.ManagedMarker) {
		problems = append(problems, "ZeroClaw service PATH override is missing")
	}
	retentionUnit, retentionTimer := paths.RetentionUnitPath(home), paths.RetentionTimerPath(home)
	unitContent, err := os.ReadFile(retentionUnit)
	if err != nil || !strings.Contains(string(unitContent), paths.ManagedMarker) {
		problems = append(problems, "OMO session retention unit is missing")
	} else {
		timerContent, timerErr := os.ReadFile(retentionTimer)
		if timerErr != nil || !strings.Contains(string(timerContent), paths.ManagedMarker) {
			problems = append(problems, "OMO session retention timer is missing")
		}
	}
	timerStatus, err := runner.Output(ctx, systemd.Command{
		Operation: "check prabu retention timer",
		Program:   "systemctl",
		Args:      []string{"--user", "is-active", paths.RetentionTimerName},
	})
	if err != nil || strings.TrimSpace(string(timerStatus)) != "active" {
		problems = append(problems, "OMO session retention timer is not active")
	}
	hostUnit := paths.OMOHostUnitPath(home)
	hostContent, err := os.ReadFile(hostUnit)
	if err != nil || !strings.Contains(string(hostContent), paths.ManagedMarker) {
		problems = append(problems, "OMO RPC host service unit is missing")
	} else {
		if !strings.Contains(string(hostContent), "SENPI_RPC_HOST_COLD_START=persistent") {
			problems = append(problems, "OMO RPC host service unit predates the persistent lifecycle (re-run setup or update)")
		}
		hostStatus, err := runner.Output(ctx, systemd.Command{
			Operation: "check OMO RPC host service",
			Program:   "systemctl",
			Args:      []string{"--user", "is-active", paths.OMOHostUnitName},
		})
		if err != nil || strings.TrimSpace(string(hostStatus)) != "active" {
			problems = append(problems, "OMO RPC host service is not active")
		}
	}
	if strings.Contains(string(config), "opencode_cli") {
		problems = append(problems, "ZeroClaw config enables opencode_cli")
	}
	instructions, err := os.ReadFile(filepath.Join(home, paths.ZeroclawWorkspace, "SOUL.md"))
	if err != nil || len(strings.TrimSpace(string(instructions))) == 0 {
		problems = append(problems, "ZeroClaw OMO delegation instructions are missing")
	}
	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(streams.out, "NOT READY: %s\n", problem)
		}
		return errors.New("prabu doctor found incomplete runtime setup")
	}
	fmt.Fprintln(streams.out, "READY: ZeroClaw and OMO Native are installed, Telegram routing is configured, and the ZeroClaw service is active.")
	fmt.Fprintln(streams.out, "OMO authentication is host-specific; use `omo login` if a delegated task reports missing credentials.")
	return nil
}
