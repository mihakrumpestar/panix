package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectFilePrefersNixOverLegacyDefault(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "panix.nix")
	require.NoError(t, os.WriteFile(path, []byte("{ }"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "panix.yml"), []byte("synthetic: ["), 0o600))

	file, err := projectFile(path)
	require.NoError(t, err)
	want, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	assert.Equal(t, want, file)

	_, err = projectFile(filepath.Join(root, "custom.nix"))
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.NotContains(t, err.Error(), "panix.yml")
}
