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
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const legacySnapshotName = "panix-snapshot-1786805167-1786805230-manual-x7k2m9.json"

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

	path := filepath.Join("..", "..", "examples", legacySnapshotName)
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
	const buildOutput = "warning: Git tree '/home/deploy/src/infra' is dirty\n" +
		"evaluation warning: the option `services.example.enable' defined in " +
		"`/home/deploy/src/infra/hosts/workstation.nix' has been renamed to `services.example.enabled'.\n" +
		"/nix/store/bh3m91dqz2390fwgmvda408f2dnl8p0s-nixos-system-workstation-26.11.20260802.6438090"

	tests := []struct {
		name        string
		showInspect bool
		marker      string
		want        string
	}{
		{name: "shared Build", marker: "warning: Git tree", want: buildOutput},
		{name: "machine Inspect", showInspect: true, marker: "OK", want: "OK"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join("..", "..", "examples", legacySnapshotName)
			themesFile := filepath.Join(t.TempDir(), "unused-themes.yml") // Select built-in themes only.
			conf, err := snapshot.Read(path, &themesFile)
			require.NoError(t, err)

			scheme, ok := conf.ResolveTheme()
			require.True(t, ok)

			mdl := newModel(t.Context(), conf, scheme, true)
			mdl.applyTheme()
			require.Empty(t, mdl.Init(), "replay should not start a workflow")

			_ = mdl.Update(zeroterm.WindowSizeMsg{Width: 140, Height: 100})
			if tt.showInspect {
				_ = mdl.Update(zeroterm.KeyPressMsg{Key: "h"})
			}

			clickReplayOutput(t, mdl, tt.marker)
			written := copyReplayOutput(t, mdl)
			want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(tt.want)) + "\x07"
			assert.Equal(t, want, written)

			notification := mdl.footer.Notification().Render()
			require.NotNil(t, notification)
			assert.Contains(t, string(style.StripANSI([]byte(notification.String()))), "Copied to clipboard")
			assert.Nil(t, mdl.workflow)
		})
	}
}

func clickReplayOutput(t *testing.T, mdl *model, marker string) {
	t.Helper()

	frame := buffer.NewLinesBufDiff()
	defer frame.Release()

	mdl.Render(frame, 1)

	for row, raw := range frame.Lines() {
		line := style.StripANSI(raw)
		if before, _, ok := bytes.Cut(line, []byte(marker)); ok {
			column := style.CellWidth(before)
			_ = mdl.Update(zeroterm.MouseClickMsg{X: column, Y: row, Button: zeroterm.MouseLeft, Lines: frame})

			return
		}
	}

	t.Fatalf("recorded output %q not found in the replay frame", marker)
}

func copyReplayOutput(t *testing.T, mdl *model) string {
	t.Helper()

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

	return string(written)
}
