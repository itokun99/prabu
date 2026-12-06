package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/itokun99/prabu/internal/bridge"
	"github.com/itokun99/prabu/internal/paths"
	"github.com/itokun99/prabu/internal/systemd"
	"github.com/itokun99/prabu/internal/zeroclawconfig"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

func runSetup(ctx context.Context, args []string, streams cliStreams) error {
	options, err := parseSetupOptions(args, streams)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if !validProviderType(options.provider) {
		return fmt.Errorf("invalid --provider %q; use a provider type such as ollama", options.provider)
	}
	if !validModelName(options.model) {
		return fmt.Errorf("invalid --model %q; model names may contain letters, numbers, '.', '_', ':', '/', '+', and '-'", options.model)
	}

	token := strings.TrimSpace(os.Getenv("PRABU_TELEGRAM_BOT_TOKEN"))
	if token == "" && (options.nonInteractive || !terminalInput(streams.in)) {
		return errors.New("Telegram bot token is required; set PRABU_TELEGRAM_BOT_TOKEN or run setup from a terminal to enter it")
	}
	if !options.yes {
		if !terminalInput(streams.in) {
			return errors.New("setup needs confirmation in a terminal; pass --yes to continue")
		}
		if err := confirmSetup(&streams); err != nil {
			return err
		}
	}

	home, err := resolveHome(options.home)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return fmt.Errorf("create home directory %s: %w", home, err)
	}
	previous, err := readInstallManifestIfPresent(home)
	if err != nil {
		return err
	}
	if previous.ZeroClawInstalled && filepath.Clean(previous.ZeroClawPath) != filepath.Join(home, ".cargo", "bin", "zeroclaw") {
		return errors.New("managed ZeroClaw install path changed; run prabu doctor before setup")
	}
	if previous.OMOInstalled && filepath.Clean(previous.OMOPath) != filepath.Join(home, ".local", "bin", "omo") {
		return errors.New("managed OMO install path changed; run prabu doctor before setup")
	}
	runner := newCommandRunner(home, streams)
	zeroClawPath := filepath.Join(home, ".cargo", "bin", "zeroclaw")
	zeroClaw, zeroClawInstalled, err := ensureProgram(ctx, runner, "zeroclaw", zeroClawPath, installerSpec{
		name:      "ZeroClaw",
		url:       zeroClawInstallerURL,
		shell:     "sh",
		shellArgs: []string{"--skip-quickstart"},
	})
	if err != nil {
		return err
	}
	omoPath := filepath.Join(home, ".local", "bin", "omo")
	omo, omoInstalled, err := ensureProgram(ctx, runner, "omo", omoPath, installerSpec{
		name:  "OMO Native",
		url:   omoInstallerURL,
		shell: "bash",
	})
	if err != nil {
		return err
	}
	manifest := installManifest{
		Version:           1,
		ZeroClawPath:      zeroClaw,
		ZeroClawInstalled: zeroClawInstalled || previous.ZeroClawInstalled,
		OMOPath:           omo,
		OMOInstalled:      omoInstalled || previous.OMOInstalled,
		ServiceManaged:    previous.ServiceManaged,
	}
	if err := writeInstallManifest(home, manifest); err != nil {
		return err
	}

	configPath := paths.ZeroclawConfigPath(home)
	config := zeroclawconfig.Config{
		Provider:    options.provider,
		Model:       options.model,
		BotToken:    token,
		ProviderKey: strings.TrimSpace(os.Getenv("PRABU_PROVIDER_API_KEY")),
	}
	if err := zeroclawconfig.WriteConfigSeed(configPath, config, home); err != nil {
		return err
	}
	patch, err := zeroclawconfig.Patch(config, home)
	if err != nil {
		return err
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "apply ZeroClaw configuration",
		Program:   zeroClaw,
		Args:      []string{"config", "patch", "-"},
		Stdin:     bytes.NewReader(patch),
		Quiet:     true,
	}); err != nil {
		return err
	}

	if err := zeroclawconfig.WriteBridgeAgentInstructions(home); err != nil {
		return err
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "install ZeroClaw user service",
		Program:   zeroClaw,
		Args:      []string{"service", "install"},
		InheritIn: true,
	}); err != nil {
		return err
	}
	manifest.ServiceManaged = true
	if err := writeInstallManifest(home, manifest); err != nil {
		return err
	}
	if err := systemd.WriteServicePathDropIn(home, zeroClaw, omo); err != nil {
		return err
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "reload user systemd configuration",
		Program:   "systemctl",
		Args:      []string{"--user", "daemon-reload"},
	}); err != nil {
		return err
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "start ZeroClaw user service",
		Program:   zeroClaw,
		Args:      []string{"service", "start"},
		InheritIn: true,
	}); err != nil {
		return err
	}
	account, err := user.Current()
	if err != nil {
		return fmt.Errorf("identify service user for systemd lingering: %w", err)
	}
	if err := runner.Run(ctx, systemd.Command{
		Operation: "enable systemd lingering for ZeroClaw",
		Program:   "sudo",
		Args:      []string{"loginctl", "enable-linger", account.Username},
		InheritIn: true,
	}); err != nil {
		return err
	}
	if err := systemd.InstallRetentionTimer(ctx, home, runner); err != nil {
		return err
	}
	if err := systemd.InstallOMOHostService(ctx, home, omo, bridge.OmoHostUnitContent(omo), runner); err != nil {
		return err
	}
	prabuPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the prabu executable: %w", err)
	}
	prabuPath, err = filepath.EvalSymlinks(prabuPath)
	if err != nil {
		return fmt.Errorf("resolve the prabu executable path: %w", err)
	}
	if err := zeroclawconfig.RegisterBridgeConfig(ctx, home, prabuPath, zeroClaw, runner); err != nil {
		return err
	}

	fmt.Fprintln(streams.out, "Prabu setup complete.")
	fmt.Fprintln(streams.out, "ZeroClaw will answer direct messages, group mentions, and topic replies.")
	fmt.Fprintf(streams.out, "OMO execution is available through %s.\n", omo)
	fmt.Fprintln(streams.out, "Delegated OMO sessions older than 30 days are pruned daily by the prabu-retention systemd timer.")
	fmt.Fprintln(streams.out, "If OMO is not authenticated on this host, run `omo login` before delegating work.")
	fmt.Fprintln(streams.out, "Authorize your Telegram account with ZeroClaw's pairing flow before using the bot in groups.")
	return nil
}
