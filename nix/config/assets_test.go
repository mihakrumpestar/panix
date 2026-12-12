package nixconfig

import (
	"io/fs"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaterialize(t *testing.T) {
	t.Parallel()

	dir, cleanup, err := Materialize()
	require.NoError(t, err)
	t.Cleanup(cleanup)

	dirInfo, err := os.Lstat(dir)
	require.NoError(t, err)
	require.True(t, dirInfo.IsDir())
	assert.Equal(t, fs.FileMode(0o700), dirInfo.Mode().Perm())

	materialized := os.DirFS(dir)

	expectedFiles := map[string][]byte{
		"eval.nix":               evaluator,
		"schema.nix":             schema,
		"workflow-defaults.json": []byte(workflowDefaults),
		"command-defaults.json":  []byte(commandDefaults),
	}

	entries, err := fs.ReadDir(materialized, ".")
	require.NoError(t, err)
	require.Len(t, entries, len(expectedFiles))

	for _, entry := range entries {
		name := entry.Name()
		expected, ok := expectedFiles[name]
		require.Truef(t, ok, "unexpected file: %s", name)

		info, infoErr := entry.Info()
		require.NoError(t, infoErr)
		assert.Equalf(t, fs.FileMode(0o600), info.Mode(), "%s", name)

		actual, readErr := fs.ReadFile(materialized, name)
		require.NoError(t, readErr)
		assert.Equalf(t, expected, actual, "%s", name)
	}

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

func TestStockGenerationListRequiresStockCommandAndFlags(t *testing.T) {
	t.Parallel()

	command := []string{"nix-env"}
	flags := []string{"--profile", "$PANIX_PROFILE_PATH", "--list-generations"}

	assert.True(t, IsStockGenerationList(command, flags))
	assert.False(t, IsStockGenerationList([]string{"nix-env-wrapper"}, flags))
	assert.False(t, IsStockGenerationList(command, []string{"--profile", "/custom/profile", "--list-generations"}))
}
