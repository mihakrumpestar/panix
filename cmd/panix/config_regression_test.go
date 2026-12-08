package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isolatedFlakeEnv(t *testing.T) []string {
	t.Helper()

	store := t.TempDir()
	t.Cleanup(func() {
		// Nix makes copied flake source directories read-only. Make the
		// disposable store removable before TempDir's own cleanup.
		err := filepath.WalkDir(store, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				err = os.Chmod(path, 0o700) //nolint:gosec // Owner-only directories need execute permission for cleanup.
			}

			return errors.Wrap(err, "clean isolated Nix store")
		})
		assert.NoError(t, err)
	})

	return []string{"NIX_CONFIG=store = local?root=" + store +
		"\nflake-registry =\nsubstitute = false\nbuilders =\nallow-import-from-derivation = false"}
}

func TestCLIUsesLiteralFlakeOutput(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	env := isolatedFlakeEnv(t)
	writeFixtureFile(t, filepath.Join(root, "panix.nix"), `{
  fleet.audit.systemConfigs."web.prod".machines.test.ssh.hostname = "127.0.0.1";
}`)

	flakeFile := filepath.Join(root, "flake.nix")

	const outputs = `{
  outputs = { self }: let
    mk = name: builtins.derivation {
      inherit name;
      system = "unsupported-panix-test-system";
      builder = "/nonexistent-panix-test-builder";
    };
  in {
    systemConfigs = {
      web.prod = %s;
      "web.prod" = mk "literal-fixture";
    };
  };
}`
	writeFixtureFile(t, flakeFile, fmt.Sprintf(outputs, `mk "nested-fixture"`))

	const (
		literal = `.#systemConfigs."web.prod"`
		nested  = `.#systemConfigs.web.prod`
	)

	wantDrv := directNixDrvPath(t, root, env, literal)
	require.NotEqual(t, directNixDrvPath(t, root, env, nested), wantDrv)

	assertClosureEval(t, root, env, literal, wantDrv)
	assertBuildPreview(t, root, env, literal)

	// Both keys exist, but preflight must not force the nested value.
	writeFixtureFile(t, flakeFile, fmt.Sprintf(outputs, `throw "selected the wrong nested output"`))
	runSuccessfulCLI(t, root, env, "config", "eval")
	assert.NoFileExists(t, filepath.Join(root, "flake.lock"))
}

func TestCLIBuildPreviewPreservesBareFlakeReference(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, "target"), 0o700))
	writeFixtureFile(t, filepath.Join(root, "panix.nix"), `{
  fleet.audit = {
    url = "target";
    nixosConfigurations.web.machines.test.ssh.hostname = "127.0.0.1";
  };
}`)

	assertBuildPreview(t, root, isolatedFlakeEnv(t), "target#nixosConfigurations.web.config.system.build.toplevel")
}

func directNixDrvPath(t *testing.T, root string, env []string, ref string) string {
	t.Helper()

	//nolint:gosec // Fixed Nix executable and local test fixtures.
	cmd := exec.CommandContext(t.Context(), "nix", "eval", "--extra-experimental-features", "nix-command flakes",
		"--offline", "--no-write-lock-file", "--raw", "--apply", "x: x.drvPath", "--", ref)
	cmd.Dir = root

	cmd.Env = append([]string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR")}, env...)

	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.True(t, strings.HasSuffix(string(output), ".drv"), "%s", output)

	return string(output)
}

func assertClosureEval(t *testing.T, root string, env []string, ref, wantDrv string) {
	t.Helper()

	stdout, _ := runSuccessfulCLI(t, root, env, "eval")

	var rows []struct {
		Installable string `json:"installable"`
		DrvPath     string `json:"drv_path"`
	}

	require.NoError(t, json.Unmarshal(stdout, &rows), "%s", stdout)
	require.Len(t, rows, 1)
	assert.Equal(t, ref, rows[0].Installable)
	assert.Equal(t, wantDrv, rows[0].DrvPath)
}

func assertBuildPreview(t *testing.T, root string, env []string, ref string) {
	t.Helper()

	stdout, _ := runSuccessfulCLI(t, root, env, "build", "--dry-run", "--output-mode=json")

	var command string

	for line := range strings.SplitSeq(strings.TrimSpace(string(stdout)), "\n") {
		var event struct {
			Event       string `json:"event"`
			Description string `json:"description"`
			Command     string `json:"command"`
		}

		require.NoError(t, json.Unmarshal([]byte(line), &event), "%s", line)

		if event.Event == "command_start" && event.Description == "build system closure" {
			command = event.Command
		}
	}

	assert.True(t, strings.HasSuffix(command, " "+ref), "build preview must select %q, got %q", ref, command)
	assert.Contains(t, string(stdout), "BUILD_OUTPUT_PATH_PLACEHOLDER")
}

func TestCLIRejectsUnrepresentableFlakeOutput(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		args []string
		key  string
	}{
		{name: "eval rejects quotes", args: []string{"eval"}, key: `"web\"prod"`},
		{name: "build rejects quotes without preflight", args: []string{"build", "--dry-run", "--validate.flakes=false"}, key: `"web\"prod"`},
		{name: "build rejects empty keys without preflight", args: []string{"build", "--dry-run", "--validate.flakes=false"}, key: `""`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := nixTestProject(t)
			writeFixtureFile(t, filepath.Join(root, "panix.nix"),
				fmt.Sprintf(`{ fleet.audit.nixosConfigurations.%s.machines.test.ssh.hostname = "127.0.0.1"; }`, tt.key))
			stdout, stderr, err := runCLI(t, root, isolatedFlakeEnv(t), tt.args...)
			require.Error(t, err, "%s\n%s", stdout, stderr)
			assert.Empty(t, stdout)
			assert.Contains(t, string(stderr), "cannot be represented as a literal Nix CLI attribute")
			assert.NotContains(t, string(stderr), "workflow_start")
		})
	}
}

func TestConfigEvalReportsFlakeEvaluationFailure(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "flake.nix"), `{
  outputs = { self }: {
    nixosConfigurations.web.config.system.build.toplevel = builtins.trace "synthetic-trace-value" (throw ''
      fixture option has the wrong type. Definition values:
      - synthetic-definition-value
    '');
  };
}`)

	stdout, stderr, err := runCLI(t, root, isolatedFlakeEnv(t), "config", "eval")

	var exit *exec.ExitError

	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Empty(t, stdout)
	assert.Contains(t, string(stderr), "nixosConfigurations.web")
	assert.Contains(t, string(stderr), "exit status 1")
	assert.Contains(t, string(stderr), "fixture option has the wrong type")
	assert.NotContains(t, string(stderr), "not found")
	assert.NotContains(t, string(stderr), "synthetic-trace-value")
	assert.NotContains(t, string(stderr), "synthetic-definition-value")
}

func TestConfigEvalPreservesExplicitEmptyNixFlags(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "empty-flags.nix", `
  fleet.local.nixosConfigurations.web.nix.build_default_flags = [ ];
  fleet.local.nixosConfigurations.web.nix.experimental_features = [ ];`)

	stdout, _ := runSuccessfulCLI(t, root, isolatedFlakeEnv(t), "config", "eval", "-c", "empty-flags.nix")

	var resolved struct {
		Fleet fleet.Fleet `json:"fleet"`
	}

	require.NoError(t, json.Unmarshal(stdout, &resolved))
	require.Equal(t, 2, resolved.Fleet.MachineCount())

	for leaf := range resolved.Fleet.AllMachines() {
		assert.Equal(t, []string{}, leaf.Installable.Nix.BuildDefaultFlags)
		assert.Equal(t, []string{}, leaf.Installable.Nix.ExperimentalFeatures)
	}
}

func TestLegacyProjectConfigDiagnostic(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		legacy string
		args   []string
	}{
		{name: "discover yml", legacy: "panix.yml", args: []string{"config", "eval"}},
		{name: "discover yaml", legacy: "panix.yaml", args: []string{"eval"}},
		{name: "explicit YAML", legacy: "old-policy.YAML", args: []string{"config", "eval", "-c", "old-policy.YAML"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeFixtureFile(t, filepath.Join(root, tt.legacy), "synthetic-legacy-only-value: [")

			stdout, stderr, err := runCLI(t, root, []string{"PATH="}, tt.args...)
			require.Error(t, err, "%s\n%s", stdout, stderr)
			assert.Empty(t, stdout)
			assert.Contains(t, string(stderr), tt.legacy)
			assert.Contains(t, string(stderr), "see the Panix release notes")
			assert.NotContains(t, string(stderr), "panix init")
			assert.NotContains(t, string(stderr), "synthetic-legacy-only-value")
		})
	}
}
