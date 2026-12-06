package main

import (
	"context"
	"errors"
	"fmt"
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
	if !executable(manifest.ZeroClawPath) {
		problems = append(problems, "ZeroClaw executable is missing")
	}
	if !executable(manifest.OMOPath) {
		problems = append(problems, "OMO Native executable is missing")
	}
	config, err := os.ReadFile(filepath.Join(home, ".zeroclaw", "config.toml"))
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
	status, err := runner.output(ctx, commandSpec{
		operation: "check ZeroClaw systemd service",
		program:   "systemctl",
		args:      []string{"--user", "is-active", "zeroclaw"},
	})
	if err != nil || strings.TrimSpace(string(status)) != "active" {
		problems = append(problems, "ZeroClaw systemd service is not active")
	}
	dropIn, err := os.ReadFile(filepath.Join(home, ".config", "systemd", "user", "zeroclaw.service.d", "10-prabu-omo.conf"))
	if err != nil || !strings.Contains(string(dropIn), managedMarker) {
		problems = append(problems, "ZeroClaw service PATH override is missing")
	}
	retentionUnit, retentionTimer := retentionUnitPaths(home)
	unitContent, err := os.ReadFile(retentionUnit)
	if err != nil || !strings.Contains(string(unitContent), managedMarker) {
		problems = append(problems, "OMO session retention unit is missing")
	} else {
		timerContent, timerErr := os.ReadFile(retentionTimer)
		if timerErr != nil || !strings.Contains(string(timerContent), managedMarker) {
			problems = append(problems, "OMO session retention timer is missing")
		}
	}
	timerStatus, err := runner.output(ctx, commandSpec{
		operation: "check prabu retention timer",
		program:   "systemctl",
		args:      []string{"--user", "is-active", "prabu-retention.timer"},
	})
	if err != nil || strings.TrimSpace(string(timerStatus)) != "active" {
		problems = append(problems, "OMO session retention timer is not active")
	}
	hostUnit := filepath.Join(home, ".config", "systemd", "user", omoHostUnitName)
	hostContent, err := os.ReadFile(hostUnit)
	if err != nil || !strings.Contains(string(hostContent), managedMarker) {
		problems = append(problems, "OMO RPC host service unit is missing")
	} else {
		hostStatus, err := runner.output(ctx, commandSpec{
			operation: "check OMO RPC host service",
			program:   "systemctl",
			args:      []string{"--user", "is-active", omoHostUnitName},
		})
		if err != nil || strings.TrimSpace(string(hostStatus)) != "active" {
			problems = append(problems, "OMO RPC host service is not active")
		}
	}
	if strings.Contains(string(config), "opencode_cli") {
		problems = append(problems, "ZeroClaw config enables opencode_cli")
	}
	instructions, err := os.ReadFile(filepath.Join(home, agentWorkspace, "SOUL.md"))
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
