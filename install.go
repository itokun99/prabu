package main

import (
	"bytes"
	"context"
	"fmt"
	"github.com/itokun99/prabu/internal/systemd"
)

const (
	zeroClawInstallerURL = "https://raw.githubusercontent.com/zeroclaw-labs/zeroclaw/master/install.sh"
	omoInstallerURL      = "https://get.omo.dev/install.sh"
)

type installerSpec struct {
	name      string
	url       string
	shell     string
	shellArgs []string
}

func ensureProgram(ctx context.Context, runner systemd.Runner, name, preferred string, installer installerSpec) (string, bool, error) {
	if systemd.Executable(preferred) {
		return preferred, false, nil
	}
	if path, err := runner.Lookup(name); err == nil {
		return path, false, nil
	}
	if err := install(ctx, runner, installer); err != nil {
		return "", false, err
	}
	if systemd.Executable(preferred) {
		return preferred, true, nil
	}
	path, err := runner.Lookup(name)
	if err != nil {
		return "", false, fmt.Errorf("%s installer completed but the executable is missing: %w", installer.name, err)
	}
	return path, true, nil
}

func install(ctx context.Context, runner systemd.Runner, installer installerSpec) error {
	script, err := runner.Output(ctx, systemd.Command{
		Operation: "download " + installer.name + " installer",
		Program:   "curl",
		Args:      []string{"-fsSL", installer.url},
	})
	if err != nil {
		return err
	}
	args := append([]string{"-s", "--"}, installer.shellArgs...)
	return runner.Run(ctx, systemd.Command{
		Operation: "run " + installer.name + " installer",
		Program:   installer.shell,
		Args:      args,
		Stdin:     bytes.NewReader(script),
	})
}
