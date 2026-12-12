package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCLIProcess lets the integration tests exercise main (including its exit
// status and stdout/stderr contract) without building a second binary.
//
//nolint:paralleltest // This process is dedicated to a single CLI invocation.
func TestCLIProcess(_ *testing.T) {
	if os.Getenv("PANIX_TEST_CLI_PROCESS") != "1" {
		return
	}

	os.Args = append(os.Args[:1], flag.Args()...)

	main()
	os.Exit(0)
}

func TestHelpShowsWorkflowDefaults(t *testing.T) {
	t.Parallel()

	for command, defaults := range map[string][]string{
		"deploy": {
			`--config="panix.nix"`,
			`--timeout=2h`,
			`--out-links-dir=".panix"`,
			`--log-file="panix.log"`,
			`--logging.progress-interval=10s`,
			`--snapshot.dir="."`,
			`--tui.command-output-max-height=8`,
			`--tui.command-output-max-lines=10000`,
			`--tui.theme="panix"`,
			`--runtime.max-concurrency=0`,
			`--runtime.disconnect-timeout=5m`,
			`--runtime.reconnect-timeout=10m`,
			`--runtime.ssh-reachability-timeout=2s`,
			`--runtime.flake-validation-timeout=60s`,
		},
		"config eval": {`--config="panix.nix"`, `--timeout=2h`, `--log-file="panix.log"`, `--output="-"`},
		"eval":        {`--config="panix.nix"`, `--timeout=2h`, `--output="-"`},
		"rollback":    {`--timeout=2h`, `--snapshot.dir="."`, `--gen=-1`},
	} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			env := []string{"PATH=", "PANIX_TIMEOUT=5m", "PANIX_LOG_FILE=other.log", "PANIX_RUNTIME_MAX_CONCURRENCY=17"}

			args := append(strings.Fields(command), "--help")
			stdout, stderr := runSuccessfulCLI(t, t.TempDir(), env, args...)
			assert.Empty(t, string(stderr))

			fields := strings.Fields(string(stdout))
			for _, want := range defaults {
				assert.Truef(t, slices.Contains(fields, want), "help is missing %s", want)
			}
		})
	}
}

func TestConfigEvalStandaloneNix(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "project policy.nix", `
  flags.activationMode.perType.nixosConfigurations = "test";
  outputTypes.team_custom.systemLevel = false;`)

	env := []string{"PANIX_TAGS=exclude-all", "PANIX_CONFIG=missing.nix"}
	stdout, stderr := runSuccessfulCLI(t, root, env, "config", "eval", "-c", "project policy.nix", "--tags", "web")

	var result struct {
		Flags struct {
			Tags           []string       `json:"tags"`
			DryRun         bool           `json:"dryRun"`
			Timeout        int64          `json:"timeout"`
			ActivationMode jsontext.Value `json:"activationMode"`
		} `json:"flags"`
		Fleet       jsontext.Value `json:"fleet"`
		OutputTypes jsontext.Value `json:"outputTypes"`
	}

	require.NoError(t, json.Unmarshal(stdout, &result), "%s", stdout)
	assert.Equal(t, []string{"web"}, result.Flags.Tags)
	assert.True(t, result.Flags.DryRun, "an unrelated CLI override must not clear saved dry-run")
	assert.Equal(t, (2 * time.Hour).Nanoseconds(), result.Flags.Timeout)
	assert.JSONEq(t, `{"allTypes":"","perType":{"nixosConfigurations":"test"}}`, string(result.Flags.ActivationMode))
	assert.JSONEq(t, `{"team_custom":{"systemLevel":false}}`, string(result.OutputTypes))
	assertResolvedFleetObjects(t, result.Fleet)
	assert.NotContains(t, string(stdout), `"output_types":`)
	assert.NotContains(t, string(stdout), `"build_on":`)
	assert.Contains(t, string(result.Fleet), `"local/nixosConfigurations/web/z-builder"`)
	assert.Contains(t, string(stderr), "detected nix implementation")
	assert.NoFileExists(t, filepath.Join(root, "flake.lock"), "target validation must not write a lock file")
}

type configEvalFleet struct {
	Flakes map[string]struct {
		Installables map[string]map[string]struct {
			BuildOn  string                     `json:"buildOn"`
			Nix      nix.NixConfig              `json:"nix"`
			Machines map[string]machine.Machine `json:"machines"`
		} `json:"installables"`
	} `json:"flakes"`
}

func assertResolvedFleetObjects(t *testing.T, data jsontext.Value) {
	t.Helper()

	var result configEvalFleet

	require.NoError(t, json.Unmarshal(data, &result))
	outputs := result.Flakes["local"].Installables["nixosConfigurations"]
	require.Contains(t, outputs, "web")
	assert.Equal(t, "z-builder", outputs["web"].BuildOn)
	assert.Contains(t, outputs["web"].Machines, "a-peer")
	assert.Contains(t, outputs["web"].Machines, "z-builder")
}

func TestConfigEvalUsesNixSSHConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	shellConfig := filepath.Join(dir, "shell-config")
	fleetConfig := filepath.Join(dir, "fleet-config")

	writeFixtureFile(t, shellConfig, "Host ssh-fixture\n HostName 192.0.2.11\n User shell-user\n Port 2211\n")
	writeFixtureFile(t, fleetConfig, "Host ssh-fixture\n HostName 192.0.2.12\n User fleet-user\n Port 2212\n")

	for _, tt := range []struct {
		name, configLine, host, user string
		port                         uint16
	}{
		{name: "inherited", host: "192.0.2.11", user: "shell-user", port: 2211},
		{name: "installable override", configLine: `nix.env.NIX_SSHOPTS = "-F ` + fleetConfig + `";`,
			host: "192.0.2.12", user: "fleet-user", port: 2212},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := nixTestProject(t)
			writeFixtureFile(t, filepath.Join(root, "panix.nix"), `{
  fleet.local.nixosConfigurations.web = {
    machines.ssh-fixture = {};
    `+tt.configLine+`
  };
}`)
			stdout, _ := runSuccessfulCLI(t, root,
				[]string{"NIX_SSHOPTS=-F " + shellConfig, "SSH_CONFIG=" + filepath.Join(dir, "ignored")}, "config", "eval")

			var result struct {
				Fleet configEvalFleet `json:"fleet"`
			}

			require.NoError(t, json.Unmarshal(stdout, &result))
			require.Len(t, result.Fleet.Flakes, 1)

			machines := result.Fleet.Flakes["local"].Installables["nixosConfigurations"]["web"].Machines
			require.Len(t, machines, 1)
			require.Contains(t, machines, "ssh-fixture")
			host := machines["ssh-fixture"]
			assert.Equal(t, "ssh-fixture", host.Name.String())
			assert.Equal(t, tt.host, host.SSH.Hostname)
			assert.Equal(t, tt.user, host.SSH.Username)
			assert.Equal(t, tt.port, host.SSH.Port)
		})
	}
}

//nolint:funlen // Keep the command cases and their expected JSON together.
func TestConfigEvalTagSelection(t *testing.T) {
	t.Parallel()

	const (
		peer    = `"local/nixosConfigurations/web/a-peer"`
		builder = `"local/nixosConfigurations/web/z-builder"`
		other   = `"local/nixosConfigurations/excluded/excluded"`
	)

	tests := []struct {
		name         string
		env          []string
		args         []string
		wantTags     []string
		wantMachines []string
	}{
		{name: "saved tags", wantTags: []string{"web"}, wantMachines: []string{peer, builder}},
		{name: "environment override", env: []string{"PANIX_TAGS=z-builder"}, wantTags: []string{"z-builder"}, wantMachines: []string{builder}},
		{
			name: "empty CLI value beats environment", env: []string{"PANIX_TAGS=z-builder"}, args: []string{"--tags="},
			wantMachines: []string{peer, builder, other},
		},
		{name: "empty environment value", env: []string{"PANIX_TAGS="}, wantMachines: []string{peer, builder, other}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := nixTestProject(t)
			writeFixtureFile(t, filepath.Join(root, "flake.nix"), `{
  outputs = { self }: {
    nixosConfigurations.web.config.system.build.toplevel = true;
    nixosConfigurations.excluded.config.system.build.toplevel = true;
  };
}`)
			writeFixtureFile(t, filepath.Join(root, "selection.nix"), `{ config, ... }: {
  imports = [ ./panix.nix ];
  flags.timeout =
    assert builtins.getEnv "PANIX_TAGS" == "";
    assert config.flags.tags == [ "web" ];
    "2h";
}`)

			args := append([]string{"config", "eval", "-c", "selection.nix"}, tt.args...)
			stdout, _ := runSuccessfulCLI(t, root, tt.env, args...)

			var result struct {
				Flags struct {
					Tags []string `json:"tags"`
				} `json:"flags"`
				Fleet jsontext.Value `json:"fleet"`
			}

			require.NoError(t, json.Unmarshal(stdout, &result), "%s", stdout)
			assert.Equal(t, tt.wantTags, result.Flags.Tags)

			for _, machine := range []string{peer, builder, other} {
				assert.Equal(t, slices.Contains(tt.wantMachines, machine), strings.Contains(string(result.Fleet), machine), "%s", machine)
			}
		})
	}
}

func TestConfigEvalNixOSShorthand(t *testing.T) {
	t.Parallel()

	const config = `{
  fleet.local.nixosConfigurations = {
    web%s = {
      ssh.hostname = "127.0.0.2";
      ssh.port = 2222;
      tags = [ "frontend" ];
    };
    excluded.machines.excluded.ssh.hostname = "127.0.0.3";
  };
}`

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "flake.nix"), `{
  outputs = { self }: {
    nixosConfigurations.web.config.system.build.toplevel = true;
    nixosConfigurations.excluded.config.system.build.toplevel = true;
  };
}`)

	configPath := filepath.Join(root, "panix.nix")
	env := []string{"NIX_CONFIG=flake-registry =\nsubstitute = false"}

	writeFixtureFile(t, configPath, fmt.Sprintf(config, ""))
	shorthand, _ := runSuccessfulCLI(t, root, env, "config", "eval", "--tags", "frontend")

	writeFixtureFile(t, configPath, fmt.Sprintf(config, ".machines.web"))
	explicit, _ := runSuccessfulCLI(t, root, env, "config", "eval", "--tags", "frontend")
	assert.JSONEq(t, string(explicit), string(shorthand))

	var result struct {
		Fleet       configEvalFleet `json:"fleet"`
		OutputTypes jsontext.Value  `json:"outputTypes"`
	}

	require.NoError(t, json.Unmarshal(shorthand, &result), "%s", shorthand)
	assert.JSONEq(t, `{}`, string(result.OutputTypes))
	flakes := result.Fleet.Flakes
	require.Len(t, flakes, 1)

	groups := flakes["local"].Installables
	require.Len(t, groups, 1)

	outputs := groups["nixosConfigurations"]
	require.Len(t, outputs, 1, "the custom tag must exclude the untagged output")
	require.Contains(t, outputs, "web")

	machines := outputs["web"].Machines
	require.Len(t, machines, 1)
	require.Contains(t, machines, "web")
	assert.Equal(t, "127.0.0.2", machines["web"].SSH.Hostname)
	assert.Equal(t, uint16(2222), machines["web"].SSH.Port)
	assert.Equal(t, []string{"frontend"}, machines["web"].Tags)
}

func TestNoTagMatchesPreservesEvaluationOrder(t *testing.T) {
	t.Parallel()

	const noMatch = "failed to filter config: no flakes in fleet after filtering"

	tests := []struct {
		name        string
		args        []string
		wantError   string
		wantLogging bool
	}{
		{name: "config eval initializes logging first", args: []string{"config", "eval"}, wantError: noMatch, wantLogging: true},
		{name: "invalid skip wins", args: []string{"config", "eval", "--skip-phases=activte"}, wantError: "unknown phase"},
		{name: "invalid theme wins", args: []string{"config", "eval", "--tui.themes-file=missing.nix"}, wantError: `themes file "missing.nix"`},
		{name: "closure eval skips deployment initialization", args: []string{"eval"}, wantError: noMatch},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stdout, stderr, err := runCLI(t, nixTestProject(t), []string{"PANIX_TAGS=no-such-tag"}, tt.args...)
			require.Error(t, err, "%s\n%s", stdout, stderr)
			assert.Empty(t, stdout)
			assert.Contains(t, string(stderr), tt.wantError)
			assert.Equal(t, tt.wantLogging, strings.Contains(string(stderr), "logger initialized"))
			assert.NotContains(t, string(stderr), "detected nix implementation")
		})
	}
}

func TestConfigEvalWithPinnedLib(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "generated.nix"), `{ lib, ... }: {
  imports = [ ./panix.nix ];
  fleet.local.nixosConfigurations.web.machines =
    lib.genAttrs [ "a-peer" "z-builder" ] (name: { tags = [ "generated-${name}" ]; });
}`)

	stdout, _ := runSuccessfulCLI(t, root, nil, "config", "eval", "-c", "generated.nix")
	assert.True(t, jsontext.Value(stdout).IsValid())
	assert.Contains(t, string(stdout), `"generated-a-peer"`)
	assert.Contains(t, string(stdout), `"generated-z-builder"`)
}

func TestConfigEvalOutputPreservesExistingProjectFile(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	path := filepath.Join(root, "panix.nix")
	want, err := os.ReadFile(path) //nolint:gosec // Disposable test project.
	require.NoError(t, err)

	stdout, stderr, err := runCLI(t, root, nil, "config", "eval", "--output=panix.nix")
	got, readErr := os.ReadFile(path) //nolint:gosec // Disposable test project.
	require.NoError(t, readErr)
	assert.True(t, bytes.Equal(want, got), "eval must leave an existing output path unchanged")
	require.Error(t, err)
	assert.Contains(t, string(stderr), "already exists")
	assert.Empty(t, stdout)
}

func TestConfigEvalOutputCreatesPrivateJSON(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	output := filepath.Join("reports", "resolved.json")
	stdout, _ := runSuccessfulCLI(t, root, nil, "config", "eval", "--output", output)
	assert.Empty(t, stdout)

	path := filepath.Join(root, output)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	data, err := os.ReadFile(path) //nolint:gosec // Disposable test project.
	require.NoError(t, err)
	assert.True(t, jsontext.Value(data).IsValid())
	assert.Contains(t, string(data), `"buildOn": "z-builder"`)
}

func TestDeployPreservesSavedDryRun(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	stdout, _ := runSuccessfulCLI(t, root, nil, "deploy", "--output-mode=json")
	assert.Contains(t, string(stdout), "BUILD_OUTPUT_PATH_PLACEHOLDER")
	assert.Contains(t, string(stdout), `"machine_count":2`)
	assert.Contains(t, string(stdout), "--store ssh-ng://root@127.0.0.1")
	assert.Contains(t, string(stdout), "--from ssh-ng://root@127.0.0.1")
	assert.Contains(t, string(stdout), "--to ssh-ng://root@127.0.0.2")
	assert.NotContains(t, string(stdout), `"phase":"activate"`)
	assert.Contains(t, string(stdout), `"event":"workflow_end"`)
	assert.NoFileExists(t, filepath.Join(root, "unexpected-build"))
}

func TestDeployRejectsFilteredBuilder(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	stdout, stderr, err := runCLI(t, root, nil, "deploy", "--dry-run", "--tags=a-peer")
	require.Error(t, err, "%s\n%s", stdout, stderr)
	assert.Contains(t, string(stderr), "buildOn")
	assert.Contains(t, string(stderr), "z-builder")
	assert.NotContains(t, string(stdout), `"event":"workflow_start"`)
}

func TestDeployRejectsDisabledBuilder(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "disabled-builder.nix", `
  fleet.local.nixosConfigurations.web.machines.z-builder.disabled = true;`)

	stdout, stderr, err := runCLI(t, root, nil, "deploy", "-c", "disabled-builder.nix", "--dry-run")
	require.Error(t, err, "%s\n%s", stdout, stderr)
	assert.Contains(t, string(stderr), `buildOn "z-builder" must name a machine in this installable after filtering`)
	assert.NotContains(t, string(stdout), `"event":"workflow_start"`)
}

func TestConfigEvalSharesLocalHostnameOverrideWithDeploy(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	env := []string{"PANIX_LOCAL_MACHINE_HOSTNAME=127.0.0.2"}

	stdout, stderr, err := runCLI(t, root, env, "deploy", "--dry-run", "--output-mode=json")
	require.Error(t, err, "%s\n%s", stdout, stderr)
	require.Contains(t, string(stderr), "buildOn")
	require.Contains(t, string(stderr), "a-peer")
	assert.NotContains(t, string(stdout), `"event":"workflow_start"`)

	stdout, stderr, err = runCLI(t, root, env, "config", "eval")
	require.Error(t, err, "eval must reject the local peer selected by PANIX_LOCAL_MACHINE_HOSTNAME")
	assert.Contains(t, string(stderr), "buildOn")
	assert.Contains(t, string(stderr), "a-peer")
	assert.Empty(t, stdout)

	stdout, _ = runSuccessfulCLI(t, root, env, "config", "eval", "--local-machine-hostname=controller.invalid")
	assert.Contains(t, string(stdout), `"localMachineHostname": "controller.invalid"`)
}

func TestConfigEvalRejectsLocalBootstrapPeerOfRemoteBuild(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "local-bootstrap.nix", `
  flags.localMachineHostname = "controller.invalid";
  fleet.local.nixosConfigurations.web.machines.a-peer.bootstrap.ssh.hostname = "controller.invalid";`)

	stdout, stderr, err := runCLI(t, root, nil, "config", "eval", "-c", "local-bootstrap.nix")
	require.Error(t, err)
	assert.Contains(t, string(stderr), `local peer "a-peer" via bootstrap.ssh`)
	assert.Empty(t, stdout)
}

//nolint:funlen // Keep the Nix policies inline with the cases exercising them.
func TestConfigEvalDeploymentSafetyAfterSelection(t *testing.T) {
	t.Parallel()

	const (
		peer         = `"local/nixosConfigurations/web/a-peer"`
		unsafePolicy = `
    bootstrap.forceBootstrapKexec = true;
    secrets = [ (source // { uid = 0; }) ];
    bootstrap.diskEncryptionKeys = [ (source // { gid = 0; }) ];`
	)

	tests := []struct {
		name       string
		policy     string
		args       []string
		wantPeer   bool
		wantErrors []string
	}{
		{
			name:   "selected peer with unsafe policy",
			policy: unsafePolicy,
			wantErrors: []string{
				"bootstrap.forceBootstrap:",
				"bootstrap.allowDestructiveActions:",
				"secrets[0].gid:",
				"bootstrap.diskEncryptionKeys[0].uid:",
			},
		},
		{name: "filtered peer with same policy", policy: unsafePolicy, args: []string{"--tags=z-builder"}},
		{name: "disabled peer with same policy", policy: unsafePolicy + "\n    disabled = true;"},
		{
			name: "selected peer with consent and root ownership",
			policy: `
    bootstrap.forceBootstrap = true;
    bootstrap.forceBootstrapKexec = true;
    bootstrap.allowDestructiveActions = true;
    secrets = [ (source // { uid = 0; gid = 0; }) ];
    bootstrap.diskEncryptionKeys = [ (source // { uid = 0; gid = 0; }) ];`,
			wantPeer: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := nixTestProject(t)
			writeFixtureFile(t, filepath.Join(root, "deployment-policy.nix"), `let
  source = { command = "printf panix-test-secret-command"; remotePath = "/run/panix-test-key"; };
in {
  imports = [ ./panix.nix ];
  fleet.local.nixosConfigurations.web.machines.a-peer = {`+tt.policy+`
  };
}`)

			stdout, stderr, err := runCLI(t, root, nil, append([]string{"config", "eval", "-c", "deployment-policy.nix"}, tt.args...)...)
			assert.NotContains(t, string(stderr), "panix-test-secret-command")

			if len(tt.wantErrors) > 0 {
				require.Error(t, err, "%s\n%s", stdout, stderr)
				assert.Empty(t, stdout)
				assert.Contains(t, string(stderr), "configuration validation errors:")
				assert.Contains(t, string(stderr), "local/nixosConfigurations/web/a-peer")

				for _, message := range tt.wantErrors {
					assert.Contains(t, string(stderr), message)
				}

				return
			}

			require.NoError(t, err, "%s\n%s", stdout, stderr)
			assert.True(t, jsontext.Value(stdout).IsValid(), "%s", stdout)
			assert.Contains(t, string(stdout), `"local/nixosConfigurations/web/z-builder"`)

			if tt.wantPeer {
				assert.Contains(t, string(stdout), peer)
			} else {
				assert.NotContains(t, string(stdout), peer)
			}
		})
	}
}

func TestDeployRejectsBuiltInCopyWithoutDestination(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "no-destination.nix", `
  fleet.local.nixosConfigurations.web.nix.copyDefaultFlags = [ ];`)

	stdout, stderr, err := runCLI(t, root, nil, "deploy", "-c", "no-destination.nix", "--dry-run", "--require-all-success")
	require.Error(t, err)
	assert.Contains(t, string(stdout)+string(stderr), "nix copy requires exactly one --to")
	assert.NotContains(t, string(stdout), "nix copy --from")
}

func TestConfigEvalChecksTargetFlake(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "flake.nix"), `{
  outputs = { self }: { nixosConfigurations.unrelated = { }; };
}`)

	_, stderr, err := runCLI(t, root, nil, "config", "eval", "--validate.flakes=false")
	require.Error(t, err, "%s", stderr)
	assert.Contains(t, string(stderr), "nixosConfigurations.web")
}

func TestConfigEvalAndDeployTreatDashPrefixedFlakeAsPath(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	target := filepath.Join(root, "--target")
	require.NoError(t, os.Mkdir(target, 0o700))
	writeFixtureFile(t, filepath.Join(target, "flake.nix"), `{
  outputs = { self }: { nixosConfigurations.web.config.system.build.toplevel = true; };
}`)
	writePanixExtension(t, root, "with-target.nix", `
  fleet.local.url = "--target";`)

	stdout, _ := runSuccessfulCLI(t, root, nil, "config", "eval", "-c", "with-target.nix")
	assert.Contains(t, string(stdout), `"url": "./--target"`)

	stdout, _ = runSuccessfulCLI(t, root, nil, "deploy", "-c", "with-target.nix", "--dry-run", "--output-mode=json")
	assert.Contains(t, string(stdout), "./--target#nixosConfigurations.web.config.system.build.toplevel")
}

func TestConfigEvalChecksBootstrapSourceEvenWhenDisabled(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "with-bootstrap-source.nix", `
  fleet.local.nixosConfigurations.web.machines.a-peer.bootstrap.diskEncryptionKeys = [{
    localPath = "./missing-test-source";
    remotePath = "/run/panix-test-source";
  }];`)

	stdout, stderr, err := runCLI(t, root, nil, "config", "eval", "-c", "with-bootstrap-source.nix", "--validate.bootstrap-secrets=false")
	require.Error(t, err)
	assert.Contains(t, string(stderr), "missing-test-source")
	assert.Empty(t, stdout)
}

func TestConfigEvalChecksSkipNamesWithoutSelectingAWorkflow(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	stdout, stderr, err := runCLI(t, root, nil, "config", "eval", "--skip-phases=activte")
	require.Error(t, err)
	assert.Contains(t, string(stderr), "unknown phase")
	assert.Contains(t, string(stderr), "activte")
	assert.Empty(t, stdout)

	stdout, _ = runSuccessfulCLI(t, root, nil, "config", "eval", "--skip-phases=inspect")
	assert.True(t, jsontext.Value(stdout).IsValid())
}

func TestDeployRejectsActivationWithoutBuildBeforeWorkflowStart(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	stdout, stderr, err := runCLI(t, root, nil, "deploy", "--dry-run", "--output-mode=json", "--skip-phases=build,transfer")
	require.Error(t, err)
	assert.Contains(t, string(stderr), "invalid phases")
	assert.Contains(t, string(stderr), "activate")
	assert.Contains(t, string(stderr), "build")
	assert.NotContains(t, string(stdout), `"event":"workflow_start"`)
}

func TestConfigEvalRejectsImportOutsideProject(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	outside := filepath.Join(t.TempDir(), "outside.nix")

	writeFixtureFile(t, outside, "{ }")
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escaped.nix")))
	writeFixtureFile(t, filepath.Join(root, "common.nix"), "{ imports = [ ./escaped.nix ]; }")
	require.NoError(t, os.Rename(filepath.Join(root, "panix.nix"), filepath.Join(root, "custom.nix")))

	_, stderr, err := runCLI(t, root, []string{"PANIX_CONFIG=custom.nix"}, "config", "eval")
	require.Error(t, err)
	assert.Contains(t, string(stderr), "forbidden in restricted mode")
}

func TestConfigEvalRejectsReadOutsidePinnedLib(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "outside-lib.nix", `
  flags.logging.logFile = builtins.readFile ((builtins.toString <panix-lib>) + "/../COPYING");`)

	stdout, stderr, err := runCLI(t, root, nil, "config", "eval", "-c", "outside-lib.nix")
	require.Error(t, err)
	assert.Empty(t, stdout)
	assert.Contains(t, string(stderr), "forbidden in restricted mode")
}

func TestInitWritesNixConfig(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	runSuccessfulCLI(t, root, nil, "init")
	assert.FileExists(t, filepath.Join(root, "panix.nix"))
}

func nixTestProject(t *testing.T) string {
	t.Helper()

	_, err := exec.LookPath("nix")
	if err != nil {
		t.Skip("requires nix on PATH")
	}

	root := t.TempDir()
	require.NoError(t, os.CopyFS(root, os.DirFS("testdata/project")))

	return root
}

func writeFixtureFile(t *testing.T, path, source string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
}

func writePanixExtension(t *testing.T, dir, file, attrs string) {
	t.Helper()

	writeFixtureFile(t, filepath.Join(dir, file), "{\n  imports = [ ./panix.nix ];"+attrs+"\n}")
}

func runSuccessfulCLI(t *testing.T, root string, extraEnv []string, args ...string) ([]byte, []byte) {
	t.Helper()

	stdout, stderr, err := runCLI(t, root, extraEnv, args...)
	require.NoError(t, err, "%s\n%s", stdout, stderr)

	return stdout, stderr
}

func runCLI(t *testing.T, root string, extraEnv []string, args ...string) ([]byte, []byte, error) {
	t.Helper()

	bin, err := os.Executable()
	require.NoError(t, err)

	testArgs := append([]string{"-test.run=^TestCLIProcess$", "--"}, args...)
	cmd := exec.CommandContext(t.Context(), bin, testArgs...) //nolint:gosec // This test binary and its test arguments.
	cmd.Dir = root

	// A local flake snapshots root. Keep mutable Nix caches out of that source tree.
	state := t.TempDir()
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + state,
		"TMPDIR=" + os.Getenv("TMPDIR"),
		"XDG_CONFIG_HOME=" + state,
		"XDG_CACHE_HOME=" + state,
		"GOCOVERDIR=" + state,
		"PANIX_TEST_CLI_PROCESS=1",
	}, extraEnv...)

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	stdout, err := cmd.Output()

	return stdout, stderr.Bytes(), err //nolint:wrapcheck // The assertions check the subprocess exit directly.
}
