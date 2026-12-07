package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const probeTestTimeout = 2 * time.Second

func fakeNixProbe(t *testing.T, body string) string {
	t.Helper()

	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("PROBE_TEST_DIR", bin)

	//nolint:gosec // test fixture must be executable.
	require.NoError(t, os.WriteFile(filepath.Join(bin, "nix"), []byte("#!/bin/sh\n"+body), 0o700))

	return bin
}

//nolint:paralleltest // The fake Nix probe overrides the process-wide PATH.
func TestValidateFlakesUsesFixedNixProbes(t *testing.T) {
	dir := fakeNixProbe(t, `
case "$1" in
  flake)
    printf '%s\n' "$@" > "$PROBE_TEST_DIR/metadata"
    printf '{}\n'
    ;;
  eval)
    printf '%s\n' "$@" > "$PROBE_TEST_DIR/eval"
    printf 'true\n'
    ;;
  *) exit 1 ;;
esac
`)
	fleetConfig := buildFleetWithTypes(t, "nixosConfigurations")
	flakeConfig, _ := fleetConfig.Flakes.Get("flake0")
	flakeConfig.URL = "path:/example with spaces"
	group, _ := flakeConfig.Installables.Get("nixosConfigurations")
	out, _ := group.Get("cfg0")
	out.Init("nixosConfigurations", "cfg0", nil, nil)
	out.Nix.BuildCommand = []string{"unexpected-build-command"}
	out.Nix.ExperimentalFeatures = []string{}

	require.NoError(t, validateFlakes(fleetConfig, probeTestTimeout))

	metadata, err := os.ReadFile(filepath.Join(dir, "metadata")) //nolint:gosec // dir is the test's temporary fixture directory.
	require.NoError(t, err)
	assert.Equal(t, []string{"flake", "metadata", "--extra-experimental-features", "nix-command flakes",
		"--no-write-lock-file", "--json", "--", "path:/example with spaces"}, strings.Split(strings.TrimSpace(string(metadata)), "\n"))

	eval, err := os.ReadFile(filepath.Join(dir, "eval")) //nolint:gosec // dir is the test's temporary fixture directory.
	require.NoError(t, err)
	assert.Equal(t, []string{"eval", "--extra-experimental-features", "nix-command flakes",
		"--no-write-lock-file", "--apply", "x: true", "--json", "--",
		"path:/example with spaces#nixosConfigurations.cfg0.config.system.build.toplevel"}, strings.Split(strings.TrimSpace(string(eval)), "\n"))
}

//nolint:paralleltest // The fake Nix probe overrides the process-wide PATH.
func TestValidateFlakesRejectsInvalidProbeResponses(t *testing.T) {
	fakeNixProbe(t, `
case "$1" in
  flake) printf 'not JSON\n' ;;
  eval) printf 'false\n' ;;
esac
`)
	fleetConfig := buildFleetWithTypes(t, "packages")

	err := validateFlakes(fleetConfig, probeTestTimeout)
	require.ErrorContains(t, err, "nix flake metadata did not return JSON")
	require.ErrorContains(t, err, `output "cfg0" in flake "flake0"`)
	require.ErrorContains(t, err, "nix eval did not return true")
}

//nolint:paralleltest // The test clears the process-wide PATH.
func TestValidateFlakesReportsMissingNix(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := validateFlakes(buildFleetWithTypes(t, "packages"), probeTestTimeout)
	require.ErrorContains(t, err, "cannot run nix validation command")
	assert.NotContains(t, err.Error(), "does not exist or is unreachable")
}

//nolint:paralleltest // The fake Nix probe overrides the process-wide PATH.
func TestValidateFlakesReportsProbeTimeout(t *testing.T) {
	fakeNixProbe(t, `
case "$1" in
  flake) printf '{}\n' ;;
  eval) while :; do :; done ;;
esac
`)

	err := validateFlakes(buildFleetWithTypes(t, "packages"), 100*time.Millisecond)
	require.ErrorContains(t, err, "nix eval timed out after 100ms")
	require.ErrorContains(t, err, `output "cfg0"`)
	assert.NotContains(t, err.Error(), "not found")
}

//nolint:paralleltest // The fake Nix probe overrides the process-wide PATH.
func TestValidateFlakesReportsMissingExecutableFromNix(t *testing.T) {
	fakeNixProbe(t, `
case "$1" in
  flake) printf '{}\n' ;;
  eval) exit 127 ;;
esac
`)

	err := validateFlakes(buildFleetWithTypes(t, "packages"), probeTestTimeout)
	require.ErrorContains(t, err, "one of its executables is missing on PATH")
	require.ErrorContains(t, err, "exit status 127")
}

//nolint:paralleltest // The fake Nix probe overrides the process-wide PATH.
func TestValidateFlakesRedactsHTTPUserinfo(t *testing.T) {
	fakeNixProbe(t, `
case "$1" in
  flake)
    printf '%s\n' "error: unable to download 'https://synthetic-user:synthetic-value@example.test/archive.tar.gz': HTTP error 401" >&2
    exit 1
    ;;
  eval) printf 'true\n' ;;
esac
`)

	err := validateFlakes(buildFleetWithTypes(t, "packages"), probeTestTimeout)
	require.ErrorContains(t, err, `flake "flake0": nix flake metadata failed: unable to download`)
	require.ErrorContains(t, err, "'https://***@example.test/archive.tar.gz': HTTP error 401")
	require.ErrorContains(t, err, "exit status 1")
	assert.NotContains(t, err.Error(), "synthetic-user")
	assert.NotContains(t, err.Error(), "synthetic-value")
}
