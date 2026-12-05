package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/snapshot"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // Without the replay guard this starts the process-wide CPU profiler.
func TestNewSnapshotDoesNotWriteRecordedProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recorded.prof")
	sentinel := []byte("keep the existing profile")
	require.NoError(t, os.WriteFile(path, sentinel, 0o600))

	conf := &config.Config{}
	conf.Flags.Profile.CPU = path

	// No theme stops initialization before it opens a terminal.
	require.ErrorIs(t, New(t.Context(), conf, true), ErrResolveTheme)

	got, err := os.ReadFile(path) //nolint:gosec // The path is inside the test's temporary directory.
	require.NoError(t, err)
	assert.True(t, bytes.Equal(sentinel, got), "replay must not overwrite the recorded profiling path")
}

func TestQuitLegacySnapshot(t *testing.T) {
	t.Parallel()

	path := filepath.Join("..", "..", "examples", "panix-snapshot-1786805167-1786805230-manual-x7k2m9.json")
	themesFile := filepath.Join(t.TempDir(), "missing-themes.nix") // Avoid reading the host's themes.
	conf, err := snapshot.Read(path, &themesFile)
	require.NoError(t, err)
	require.Nil(t, conf.Fleet.Logs, "the older snapshot lacks the live fleet log")

	mdl := model{conf: conf, isSnapshot: true}

	cmd := mdl.handleQuit()
	require.NotNil(t, cmd)
	assert.IsType(t, zeroterm.QuitCmd(), cmd())
	require.NoError(t, mdl.err)
}
