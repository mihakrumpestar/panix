package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const webClosureRef = ".#nixosConfigurations.web.config.system.build.toplevel"

func TestClosureEvalSelectedInstallable(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	name := "panix-closure-eval-" + filepath.Base(filepath.Dir(root))
	writeFixtureFile(t, filepath.Join(root, "flake.nix"), fmt.Sprintf(`{
  inputs.fixture.url = "path:./input";
  outputs = { self, fixture }: {
    nixosConfigurations.web.config.system.build.toplevel = builtins.derivation {
      name = %q;
      system = "unsupported-panix-test-system";
      builder = "/nonexistent-panix-test-builder";
    };
  };
}`, name))

	stdout, _ := runSuccessfulCLI(t, root, nil, "eval")
	assert.NoFileExists(t, filepath.Join(root, "flake.lock"))
	assert.NoFileExists(t, filepath.Join(root, "unexpected-build"))

	var rows []struct {
		Installable string `json:"installable"`
		DrvPath     string `json:"drv_path"`
	}

	require.NoError(t, json.Unmarshal(stdout, &rows), "eval stdout must be a closure array")
	require.Len(t, rows, 1, "both selected web machines share an installable")
	assert.Equal(t, webClosureRef, rows[0].Installable)

	// Ask Nix for both paths without building, and check that eval left the output absent.
	probe := exec.CommandContext(t.Context(), "nix", "eval", //nolint:gosec // Fixed local Nix and fixture arguments.
		"--extra-experimental-features", "nix-command flakes", "--offline", "--no-write-lock-file",
		"--option", "allow-import-from-derivation", "false",
		"--json", "--apply", "x: { drv = x.drvPath; out = x.outPath; }", "--", webClosureRef)
	probe.Dir = root
	probe.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR")}

	var diagnostic bytes.Buffer

	probe.Stderr = &diagnostic

	paths, err := probe.Output()
	require.NoError(t, err, "%s", diagnostic.String())

	var expected struct {
		DrvPath string `json:"drv"`
		OutPath string `json:"out"`
	}

	require.NoError(t, json.Unmarshal(paths, &expected), "%s", paths)
	require.NotEmpty(t, expected.DrvPath)
	assert.Equal(t, expected.DrvPath, rows[0].DrvPath)
	require.True(t, filepath.IsAbs(expected.OutPath), "expected an absolute output path, got %q", expected.OutPath)
	_, err = os.Lstat(expected.OutPath)
	require.ErrorIs(t, err, os.ErrNotExist, "output %s must not be realized", expected.OutPath)

	checkClosureEvalSelection(t, root, stdout)
}

func checkClosureEvalSelection(t *testing.T, root string, original []byte) {
	t.Helper()

	// The peer selects the same closure, but excludes its configured builder.
	// Closure evaluation does not initialize SSH or require a deployable fleet.
	peer, _ := runSuccessfulCLI(t, root, nil, "eval", "--tags=a-peer")
	assert.JSONEq(t, string(original), string(peer))

	t.Run("deduplicates a custom type with the same closure reference", func(t *testing.T) {
		t.Parallel()

		writePanixExtension(t, root, "alias.nix", `
  output_types.alias = {
    system_level = true;
    output_type_attr = "nixosConfigurations";
    build_path = "config.system.build.toplevel";
  };
  fleet.local.alias.web.machines.alternate = { };`)

		alias, _ := runSuccessfulCLI(t, root, nil, "eval", "-c", "alias.nix")
		assert.JSONEq(t, string(original), string(alias))
	})
}

func TestClosureEvalRejectsUndeclaredOutputType(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writePanixExtension(t, root, "undeclared.nix", `
  fleet.local.undeclared.demo.machines.demo.ssh.hostname = "127.0.0.1";`)

	for _, command := range [][]string{{"eval"}, {"build", "--dry-run"}} {
		t.Run(command[0], func(t *testing.T) {
			t.Parallel()

			// Match the valid web output, not the undeclared demo group.
			args := slices.Concat(command, []string{"-c", "undeclared.nix", "--tags=web"})
			stdout, stderr, err := runCLI(t, root, []string{"NIX_CONFIG=store = dummy://"}, args...)
			require.Error(t, err, "%s\n%s", stdout, stderr)
			assert.Contains(t, string(stderr), "fleet.local.undeclared: unknown output type 'undeclared'")

			if command[0] == "eval" {
				assert.Empty(t, stdout)
			}
		})
	}
}

func TestClosureEvalRejectsImportFromDerivation(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "flake.nix"), `{
  inputs.fixture.url = "path:./input";
  nixConfig.allow-import-from-derivation = true;
  outputs = { self, fixture }: {
    nixosConfigurations.web.config.system.build.toplevel = import (builtins.derivation {
      name = "panix-closure-eval-ifd";
      system = "unsupported-panix-test-system";
      builder = "/nonexistent-panix-test-builder";
    });
  };
}`)

	// Simulate trusting the flake setting without reading or changing the user's trust.
	dataHome := t.TempDir()
	trustDir := filepath.Join(dataHome, "nix")
	require.NoError(t, os.Mkdir(trustDir, 0o700))
	writeFixtureFile(t, filepath.Join(trustDir, "trusted-settings.json"), `{"allow-import-from-derivation":{"true":true}}`)

	env := []string{"XDG_DATA_HOME=" + dataHome, "NIX_CONFIG=builders =\nsubstitute = false"}
	stdout, stderr, err := runCLI(t, root, env, "eval")
	require.Error(t, err, "%s\n%s", stdout, stderr)
	assert.Contains(t, string(stderr), "'allow-import-from-derivation' is disabled")
	assert.Empty(t, stdout)
	assert.NoFileExists(t, filepath.Join(root, "flake.lock"))
	assert.NoFileExists(t, filepath.Join(root, "unexpected-build"))
}
