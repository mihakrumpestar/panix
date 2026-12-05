package nixconfig

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // This test replaces PATH.
func TestEvaluateRejectsMissingNixpkgsLibrary(t *testing.T) {
	const nixStore = `#!/bin/sh
set -eu
test "$#" -eq 7
case "$*" in
	"--store dummy:// --print-fixed-path --recursive sha256 sha256-"*" source")
		printf '%s\n' "$PANIX_TEST_MISSING_SOURCE" ;;
	*) exit 1 ;;
esac
`

	const nix = `#!/bin/sh
: > "$PANIX_TEST_NIX_MARKER"
exit 1
`

	dir := t.TempDir()
	marker := filepath.Join(dir, "nix-invoked")
	t.Setenv("PATH", dir)
	t.Setenv("PANIX_TEST_MISSING_SOURCE", filepath.Join(dir, "missing-source"))
	t.Setenv("PANIX_TEST_NIX_MARKER", marker)

	for name, script := range map[string]string{"nix-store": nixStore, "nix": nix} {
		err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700) //nolint:gosec // Private test executables.
		require.NoError(t, err)
	}

	configFile := filepath.Join(dir, "panix.nix")
	require.NoError(t, os.WriteFile(configFile, []byte("{}"), fileMode))

	_, err := Evaluate(configFile, `{ configFile }: { result = import (/. + configFile); }`)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "pinned nixpkgs.lib is not in the local Nix store")
	require.ErrorContains(t, err, "devenv shell")
	assert.NoFileExists(t, marker)
}
