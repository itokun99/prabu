package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/itokun99/prabu/internal/bridge"
	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/systemd"
	"os"
	"path/filepath"
)

type lifecycleOptions struct {
	home string
	yes  bool
}

func runUpdate(ctx context.Context, args []string, streams cliStreams) error {
	options, help, err := parseLifecycleOptions(args, streams, lifecycleCommand{name: "update", confirm: true})
	if err != nil || help {
		return err
	}
	if !options.yes {
		return errors.New("pass --yes to update managed runtimes")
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
	zeroClaw, err := runner.Lookup("zeroclaw")
	if err != nil {
		return err
	}
	if filepath.Clean(zeroClaw) != filepath.Clean(manifest.ZeroClawPath) {
		return errors.New("ZeroClaw executable differs from Prabu's install manifest")
	}
	omo, err := runner.Lookup("omo")
	if err != nil {
		return err
	}
	if filepath.Clean(omo) != filepath.Clean(manifest.OMOPath) {
		return errors.New("OMO Native executable differs from Prabu's install manifest")
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "update ZeroClaw",
		Program:   zeroClaw,
		Args:      []string{"update", "--force"},
		InheritIn: true,
	}); err != nil {
		return err
	}
	if manifest.OMOInstalled {
		if err := install(ctx, runner, installerSpec{name: "OMO Native", url: omoInstallerURL, shell: "bash"}); err != nil {
			return err
		}
	} else if err := runner.Run(ctx, systemd.Command{
		Operation: "update OMO Native",
		Program:   omo,
		Args:      []string{"update"},
		InheritIn: true,
	}); err != nil {
		return err
	}
	if manifest.ServiceManaged {
		if err := runner.Run(ctx, systemd.Command{
			Operation: "restart ZeroClaw service after update",
			Program:   zeroClaw,
			Args:      []string{"service", "restart"},
			InheritIn: true,
		}); err != nil {
			return err
		}
	}
	// Rewrite the managed OMO host unit so hosts installed before the
	// persistent lifecycle pick up SENPI_RPC_HOST_COLD_START=persistent.
	if err := systemd.InstallOMOHostService(ctx, home, omo, bridge.OmoHostUnitContent(omo), runner); err != nil {
		return err
	}
	fmt.Fprintln(streams.out, "Updated ZeroClaw and OMO Native; user config and workspace were preserved.")
	return nil
}

func runUninstall(ctx context.Context, args []string, streams cliStreams) error {
	options, help, err := parseLifecycleOptions(args, streams, lifecycleCommand{name: "uninstall", confirm: true})
	if err != nil || help {
		return err
	}
	if !options.yes {
		return errors.New("uninstall removes managed binaries and services; pass --yes to confirm")
	}
	home, err := resolveHome(options.home)
	if err != nil {
		return err
	}
	manifest, err := readInstallManifest(home)
	if err != nil {
		return err
	}
	if manifest.ZeroClawInstalled && filepath.Clean(manifest.ZeroClawPath) != filepath.Join(home, ".cargo", "bin", "zeroclaw") {
		return errors.New("refusing to remove ZeroClaw outside Prabu's managed install path")
	}
	if manifest.OMOInstalled && filepath.Clean(manifest.OMOPath) != filepath.Join(home, ".local", "bin", "omo") {
		return errors.New("refusing to remove OMO Native outside Prabu's managed install path")
	}
	runner := newCommandRunner(home, streams)
	if manifest.ServiceManaged {
		zeroClaw, err := runner.Lookup("zeroclaw")
		if err != nil {
			return err
		}
		if filepath.Clean(zeroClaw) != filepath.Clean(manifest.ZeroClawPath) {
			return errors.New("ZeroClaw executable differs from Prabu's install manifest")
		}
		for _, action := range []string{"stop", "uninstall"} {
			if err := runner.Run(ctx, systemd.Command{
				Operation: "remove ZeroClaw service",
				Program:   zeroClaw,
				Args:      []string{"service", action},
				InheritIn: true,
			}); err != nil {
				return err
			}
		}
	}
	for _, timerAction := range []string{"disable", "stop"} {
		if err := runner.Run(ctx, systemd.Command{
			Operation: "disable prabu retention timer",
			Program:   "systemctl",
			Args:      []string{"--user", timerAction, paths.RetentionTimerName},
		}); err != nil {
			return err
		}
	}
	for _, hostAction := range []string{"disable", "stop"} {
		if err := runner.Run(ctx, systemd.Command{
			Operation: "disable OMO RPC host service",
			Program:   "systemctl",
			Args:      []string{"--user", hostAction, paths.OMOHostUnitName},
		}); err != nil {
			return err
		}
	}
	if err := systemd.RemoveOMOHostUnit(home); err != nil {
		return err
	}
	if err := systemd.RemoveServicePathDropIn(home); err != nil {
		return err
	}
	if err := systemd.RemoveRetentionTimer(home); err != nil {
		return err
	}
	if manifest.ServiceManaged {
		if err := runner.Run(ctx, systemd.Command{
			Operation: "reload user systemd configuration",
			Program:   "systemctl",
			Args:      []string{"--user", "daemon-reload"},
		}); err != nil {
			return err
		}
	}
	if manifest.ZeroClawInstalled {
		if err := removeIfPresent(manifest.ZeroClawPath); err != nil {
			return err
		}
	}
	if manifest.OMOInstalled {
		if err := removeIfPresent(manifest.OMOPath); err != nil {
			return err
		}
	}
	if err := removeIfPresent(installManifestPath(home)); err != nil {
		return err
	}
	fmt.Fprintln(streams.out, "Removed Prabu-managed services and binaries; ZeroClaw and OMO user data were preserved.")
	return nil
}

type lifecycleCommand struct {
	name    string
	confirm bool
}

func parseLifecycleOptions(args []string, streams cliStreams, command lifecycleCommand) (lifecycleOptions, bool, error) {
	var options lifecycleOptions
	flags := newFlagSet(command.name, streams)
	flags.StringVar(&options.home, "home", "", "home directory to inspect")
	if command.confirm {
		flags.BoolVar(&options.yes, "yes", false, "confirm this operation")
	}
	if err := parseFlags(flags, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return lifecycleOptions{}, true, nil
		}
		return lifecycleOptions{}, false, err
	}
	return options, false, nil
}

func removeIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}
