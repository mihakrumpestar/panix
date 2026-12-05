package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errTestPhase = errors.New("test phase failed")

func TestWithPanixConfig(t *testing.T) {
	t.Parallel()

	inputs := panixFixtureInputs{
		Phase:                   phaseBootstrap,
		Scope:                   testScopeBoth,
		E2EDir:                  "/example/e2e with spaces",
		KeyPath:                 "/example/key-file",
		KexecInstallerPath:      "/example/kexec.tar.gz",
		NixInstallerPath:        "/example/nix-installer",
		ISOHardwareConfigPath:   "/example/iso-hardware.nix",
		KexecHardwareConfigPath: "/example/generated hardware.nix",
	}

	var configDir string

	err := withPanixConfig(inputs, func(config panixConfig) error {
		configDir = filepath.Dir(config.path)

		require.Equal(t, phaseBootstrap, config.phase)
		require.Equal(t, "panix.nix", filepath.Base(config.path))
		require.FileExists(t, config.path)

		data, err := os.ReadFile(filepath.Join(configDir, "fixture-input.json")) //nolint:gosec // test-owned scratch file
		require.NoError(t, err, "read staged fixture inputs")

		assert.JSONEq(t, `{
			"phase": "bootstrap",
			"scope": "both",
			"e2eDir": "/example/e2e with spaces",
			"keyPath": "/example/key-file",
			"kexecInstallerPath": "/example/kexec.tar.gz",
			"nixInstallerPath": "/example/nix-installer",
			"isoHardwareConfigPath": "/example/iso-hardware.nix",
			"kexecHardwareConfigPath": "/example/generated hardware.nix",
			"ports": {
				"nixos-iso-vm": 10022,
				"kexec-vm": 10023,
				"nixos-iso-vm-remote": 10025,
				"kexec-vm-remote": 10026,
				"debian-nix-vm": 10027,
				"debian-nonix-vm": 10028
			}
		}`, string(data))

		return errTestPhase
	})
	require.ErrorIs(t, err, errTestPhase)

	_, err = os.Stat(configDir)
	assert.ErrorIs(t, err, os.ErrNotExist, "phase config directory not removed: %q", configDir)
}

func TestNixInstallGuestUsesPlainDebianAndIsAirGapped(t *testing.T) {
	t.Parallel()

	spec := debianNonixVM.spec()
	assert.Equal(t, plainDebian, spec.base)
	assert.Equal(t, "seed-nonix-iso", spec.seedAttr)
	assert.Equal(t, wantAirGappedNetdev, userNetdev(spec.port, spec.network))
}

func TestRunPanixDeployToLog(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-panix")

	const script = `#!/bin/sh
IFS= read -r input || exit 18
printf '%s\n' "$@" "$input"
printf '%s\n' 'intentional activation failure' >&2
exit 17
`

	err := os.WriteFile(bin, []byte(script), 0o700) //nolint:gosec // test-owned executable
	require.NoError(t, err)
	t.Setenv("PANIX_BIN", bin)

	const input = "caller stdin"

	inputPath := filepath.Join(dir, "stdin")
	require.NoError(t, os.WriteFile(inputPath, []byte(input+"\n"), filePerm))

	stdin, err := os.Open(inputPath) //nolint:gosec // test-owned scratch file
	require.NoError(t, err)

	oldStdin := os.Stdin
	os.Stdin = stdin

	t.Cleanup(func() {
		os.Stdin = oldStdin

		closeWithoutErrCheck(stdin)
	})
	useTestLogDir(t, dir)

	config := panixConfig{path: filepath.Join(dir, "panix config.nix"), phase: phaseDeploy}
	outputPath := filepath.Join(dir, "rollback-output.log")

	err = runPanixDeployToLog(config, []string{"--tags", "test-vm-failing"}, outputPath)

	var exitErr *exec.ExitError

	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, 17, exitErr.ExitCode())

	data, err := os.ReadFile(outputPath) //nolint:gosec // test-owned scratch file
	require.NoError(t, err)

	expected := strings.Join([]string{
		"deploy", "-c", config.path, "--exit-on-complete", "--log", "--log-file", filepath.Join(dir, "panix-deploy.log"),
		"--tags", "test-vm-failing", input, "intentional activation failure", "",
	}, "\n")
	assert.Equal(t, expected, string(data))

	t.Setenv("PANIX_BIN", filepath.Join(dir, "missing-panix"))

	err = runPanixDeployToLog(config, nil, outputPath)
	assert.ErrorIs(t, err, os.ErrNotExist, "a startup failure must remain a non-exit error")
}
