package main

import (
	"bytes"
	"encoding/json"
	"github.com/itokun99/prabu/internal/paths"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type lifecycleFixture struct {
	configPath         string
	soulPath           string
	zeroPath           string
	omoPath            string
	unitPath           string
	dropInPath         string
	manifestPath       string
	secretPath         string
	retentionUnitPath  string
	retentionTimerPath string
	omoHostUnitPath    string
}

func TestDoctor_reportsReadyForInstalledPrabuStack(t *testing.T) {
	cli := newPrabuCLI(t)
	fixture := cli.installLifecycleState(t)

	output, err := cli.run(t, prabuInvocation{
		args: []string{"doctor", "--home", cli.home},
	})
	if err != nil {
		t.Fatalf("prabu doctor failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "READY") {
		t.Fatalf("doctor did not report the ready stack:\n%s", output)
	}
	if _, err := os.Stat(fixture.zeroPath); err != nil {
		t.Errorf("ZeroClaw executable missing: %v", err)
	}
	if _, err := os.Stat(fixture.omoPath); err != nil {
		t.Errorf("OMO executable missing: %v", err)
	}
}

func TestDoctor_rejectsUnversionedInstallManifest(t *testing.T) {
	cli := newPrabuCLI(t)
	fixture := cli.installLifecycleState(t)
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(readTestFile(t, fixture.manifestPath), &manifest); err != nil {
		t.Fatalf("decode lifecycle manifest fixture: %v", err)
	}
	delete(manifest, "version")
	unversioned, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("encode unversioned lifecycle manifest: %v", err)
	}
	writeTestFile(t, fixture.manifestPath, unversioned, 0o600)

	output, err := cli.run(t, prabuInvocation{
		args: []string{"doctor", "--home", cli.home},
	})
	if err == nil {
		t.Fatalf("doctor accepted an unversioned install manifest:\n%s", output)
	}
	if !strings.Contains(output, "unsupported Prabu install manifest version 0") {
		t.Fatalf("doctor did not explain the unsupported manifest version:\n%s", output)
	}
}

func TestUpdate_preservesConfigurationSecretsAndWorkspace(t *testing.T) {
	cli := newPrabuCLI(t)
	fixture := cli.installLifecycleState(t)
	configBefore := readTestFile(t, fixture.configPath)
	secretBefore := readTestFile(t, fixture.secretPath)
	soulBefore := readTestFile(t, fixture.soulPath)

	output, err := cli.run(t, prabuInvocation{
		args: []string{"update", "--home", cli.home, "--yes"},
	})
	if err != nil {
		t.Fatalf("prabu update failed: %v\n%s", err, output)
	}
	for _, path := range []string{
		filepath.Join(cli.home, ".prabu-zero-updated"),
		filepath.Join(cli.home, ".prabu-omo-updated"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("upstream update did not produce state %s: %v", path, err)
		}
	}
	if got := readTestFile(t, fixture.configPath); !bytes.Equal(got, configBefore) {
		t.Error("update changed ZeroClaw config")
	}
	if got := readTestFile(t, fixture.secretPath); !bytes.Equal(got, secretBefore) {
		t.Error("update changed stored secret state")
	}
	if got := readTestFile(t, fixture.soulPath); !bytes.Equal(got, soulBefore) {
		t.Error("update changed agent workspace instructions")
	}
	unit, unitErr := os.ReadFile(fixture.omoHostUnitPath)
	if unitErr != nil {
		t.Fatalf("update must leave the managed OMO host unit at %s: %v", fixture.omoHostUnitPath, unitErr)
	}
	if !strings.Contains(string(unit), "SENPI_RPC_HOST_COLD_START=persistent") {
		t.Errorf("update must rewrite the managed OMO host unit for the persistent lifecycle:\n%s", unit)
	}
}

func TestUninstall_removesManagedRuntimeButPreservesUserData(t *testing.T) {
	cli := newPrabuCLI(t)
	fixture := cli.installLifecycleState(t)
	configBefore := readTestFile(t, fixture.configPath)
	soulBefore := readTestFile(t, fixture.soulPath)
	secretBefore := readTestFile(t, fixture.secretPath)

	output, err := cli.run(t, prabuInvocation{
		args: []string{"uninstall", "--home", cli.home, "--yes"},
	})
	if err != nil {
		t.Fatalf("prabu uninstall failed: %v\n%s", err, output)
	}
	for _, path := range []string{fixture.zeroPath, fixture.omoPath, fixture.unitPath, fixture.dropInPath, fixture.manifestPath, fixture.retentionUnitPath, fixture.retentionTimerPath, fixture.omoHostUnitPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("managed runtime path remains after uninstall: %s (%v)", path, err)
		}
	}
	if got := readTestFile(t, fixture.configPath); !bytes.Equal(got, configBefore) {
		t.Error("uninstall removed or changed ZeroClaw user config")
	}
	if got := readTestFile(t, fixture.soulPath); !bytes.Equal(got, soulBefore) {
		t.Error("uninstall removed or changed user workspace")
	}
	if got := readTestFile(t, fixture.secretPath); !bytes.Equal(got, secretBefore) {
		t.Error("uninstall removed or changed encrypted secret state")
	}
}

func (cli prabuCLI) installLifecycleState(t *testing.T) lifecycleFixture {
	t.Helper()
	fx := lifecycleFixture{
		configPath:         filepath.Join(cli.home, ".zeroclaw", "config.toml"),
		soulPath:           filepath.Join(cli.home, ".zeroclaw", "agents", "prabu", "workspace", "SOUL.md"),
		zeroPath:           filepath.Join(cli.home, ".cargo", "bin", "zeroclaw"),
		omoPath:            filepath.Join(cli.home, ".local", "bin", "omo"),
		unitPath:           filepath.Join(paths.SystemdUserDir(cli.home), "zeroclaw.service"),
		dropInPath:         paths.ZeroclawServiceDropIn(cli.home),
		manifestPath:       filepath.Join(cli.home, ".config", "prabu", "install.json"),
		secretPath:         filepath.Join(cli.home, ".zeroclaw", "secrets", "telegram.enc"),
		retentionUnitPath:  paths.RetentionUnitPath(cli.home),
		retentionTimerPath: paths.RetentionTimerPath(cli.home),
		omoHostUnitPath:    paths.OMOHostUnitPath(cli.home),
	}
	for _, directory := range []string{
		filepath.Dir(fx.configPath),
		filepath.Dir(fx.soulPath),
		filepath.Dir(fx.zeroPath),
		filepath.Dir(fx.omoPath),
		filepath.Dir(fx.unitPath),
		filepath.Dir(fx.dropInPath),
		filepath.Dir(fx.manifestPath),
		filepath.Dir(fx.secretPath),
	} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create lifecycle fixture directory: %v", err)
		}
	}
	for source, destination := range map[string]string{
		filepath.Join(cli.bin, "zeroclaw"): fx.zeroPath,
		filepath.Join(cli.bin, "omo"):      fx.omoPath,
	} {
		content := readTestFile(t, source)
		if err := os.WriteFile(destination, content, 0o700); err != nil {
			t.Fatalf("install lifecycle fixture executable: %v", err)
		}
	}
	writeTestFile(t, fx.configPath, []byte(`schema_version = 4

[providers.models.ollama.prabu]
model = "llama3.1"
context_window = 1000000

[risk_profiles.prabu]
level = "supervised"
workspace_only = true
allowed_commands = ["omo"]
auto_approve = []
always_ask = []

[agents.prabu]
model_provider = "ollama.prabu"
risk_profile = "prabu"
channels = ["telegram.prabu"]

[channels.telegram.prabu]
enabled = true
mention_only = true
per_user_session = true

[tools]
optional = []

[shell_tool]
timeout_secs = 1800

[[mcp.servers]]
name = "prabu-bridge"
command = "prabu"

[mcp_bundles.prabu]
servers = ["prabu-bridge"]
`), 0o600)
	writeTestFile(t, fx.soulPath, []byte("operator-authored workspace data\n"), 0o600)
	writeTestFile(t, fx.unitPath, []byte("[Service]\nExecStart=/managed/zeroclaw\n"), 0o600)
	writeTestFile(t, fx.dropInPath, []byte(paths.ManagedMarker+"\n[Service]\nEnvironment=PATH=%h/.local/bin\n"), 0o600)
	writeTestFile(t, fx.secretPath, []byte("enc:fixture\n"), 0o600)
	writeTestFile(t, fx.retentionUnitPath, []byte(paths.ManagedMarker+"\n[Service]\nExecStart=/usr/local/bin/prabu prune-sessions\n"), 0o600)
	writeTestFile(t, fx.retentionTimerPath, []byte(paths.ManagedMarker+"\n[Timer]\nOnCalendar=daily\n"), 0o600)
	writeTestFile(t, fx.omoHostUnitPath, []byte(paths.ManagedMarker+"\n[Service]\nEnvironment=\"SENPI_RPC_HOST_COLD_START=persistent\"\nExecStart=/usr/local/bin/omo host ensure\n"), 0o600)
	manifest, err := json.Marshal(struct {
		Version           int    `json:"version"`
		ZeroClawPath      string `json:"zeroclaw_path"`
		ZeroClawInstalled bool   `json:"zeroclaw_installed"`
		OMOPath           string `json:"omo_path"`
		OMOInstalled      bool   `json:"omo_installed"`
		ServiceManaged    bool   `json:"service_managed"`
	}{
		Version:           1,
		ZeroClawPath:      fx.zeroPath,
		ZeroClawInstalled: true,
		OMOPath:           fx.omoPath,
		OMOInstalled:      true,
		ServiceManaged:    true,
	})
	if err != nil {
		t.Fatalf("encode lifecycle manifest: %v", err)
	}
	writeTestFile(t, fx.manifestPath, manifest, 0o600)
	return fx
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}

func writeTestFile(t *testing.T, path string, contents []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, contents, mode); err != nil {
		t.Fatalf("write fixture %s: %v", path, err)
	}
}
