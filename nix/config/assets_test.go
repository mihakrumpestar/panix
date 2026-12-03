package nixconfig

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaterialize(t *testing.T) {
	t.Parallel()

	dir, cleanup, err := Materialize()
	require.NoError(t, err)
	t.Cleanup(cleanup)

	materialized := os.DirFS(dir)

	expectedFiles := map[string][]byte{
		"eval.nix":               evaluator,
		"schema.nix":             schema,
		"workflow-defaults.json": []byte(workflowDefaults),
		"command-defaults.json":  []byte(commandDefaults),
	}
	for name, expected := range expectedFiles {
		actual, readErr := fs.ReadFile(materialized, name)
		require.NoError(t, readErr)
		assert.Equal(t, expected, actual)
	}

	entries, err := fs.ReadDir(materialized, ".")
	require.NoError(t, err)
	assert.Len(t, entries, len(expectedFiles))
	require.NoError(t, filepath.WalkDir(dir, checkPrivateModes(t)))

	cleanup()

	_, err = os.Stat(dir)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestFixedCommandArgvIsIndependent(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		argv func() []string
		want []string
	}{
		{NixExperimentalFeatures, []string{"--extra-experimental-features", "nix-command flakes"}},
		{StockNixosInstallCommand, []string{"nixos-install"}},
	} {
		args := tt.argv()
		require.Equal(t, tt.want, args)
		args[0] = "changed"

		assert.Equal(t, tt.want, tt.argv())
	}
}

func checkPrivateModes(t *testing.T) fs.WalkDirFunc {
	t.Helper()

	return func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		info, err := entry.Info()
		require.NoError(t, err)

		if entry.IsDir() {
			assert.Equalf(t, fs.FileMode(0o700), info.Mode().Perm(), "%s", name)
		} else {
			assert.Equalf(t, fs.FileMode(fileMode), info.Mode(), "%s", name)
		}

		return nil
	}
}
