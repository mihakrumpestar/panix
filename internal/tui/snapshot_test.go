package tui

import (
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/snapshot"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
	"github.com/mihakrumpestar/panix/pkg/xpath"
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

//nolint:paralleltest // Isolates clipboard commands on PATH and captures the terminal fallback on stdout.
func TestSnapshotReplayCopiesSelectedLog(t *testing.T) {
	const text = "saved command output"

	mdl := newTestModel(true)
	require.Empty(t, mdl.Init(), "replay should not start a workflow")

	path := xpath.New("snapshot", "command")
	output := buffer.NewLinesBuf()
	output.WriteString(text)

	frame := buffer.NewLinesBufDiff()
	frame.AppendFrom(mdl.viewports.RenderViewportVersioned(path, output, 1, 0))
	_ = mdl.Update(zeroterm.MouseClickMsg{X: 1, Y: 1, Lines: frame})
	require.Equal(t, path, mdl.viewports.GetActiveInnerViewportXpath())

	clipboard, err := os.CreateTemp(t.TempDir(), "clipboard")
	require.NoError(t, err)
	t.Setenv("PATH", filepath.Dir(clipboard.Name()))

	previous := os.Stdout
	os.Stdout = clipboard

	defer func() {
		os.Stdout = previous

		assert.NoError(t, clipboard.Close())
	}()

	_ = mdl.Update(zeroterm.KeyPressMsg{Key: "ctrl+c"})

	_, err = clipboard.Seek(0, io.SeekStart)
	require.NoError(t, err)

	written, err := io.ReadAll(clipboard)
	require.NoError(t, err)

	want := "\x1b]52;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
	assert.True(t, bytes.Equal([]byte(want), written), "clipboard output = %q, want %q", written, want)
	assert.Nil(t, mdl.workflow)
}
