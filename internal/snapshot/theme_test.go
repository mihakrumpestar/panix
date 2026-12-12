package snapshot

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

const (
	legacyThemesFileName = "panix-themes.yml"
	customThemeYAML      = "themes:\n  custom: {}\n"
)

// newSnapshotConfig builds a snapshot-ready config carrying only the theme
// context a snapshot needs: flags.tui.theme and flags.tui.themesFile.
func newSnapshotConfig(themeName, themesFile string) *config.Config {
	conf := newSnapshotTestConfig()
	conf.Flags.Tui.Theme = themeName
	conf.Flags.Tui.ThemesFile = themesFile

	return conf
}

// writeSnapshot writes conf and returns the produced snapshot path.
func writeSnapshot(t *testing.T, dir string, conf *config.Config) string {
	t.Helper()

	require.NoError(t, Write(dir, conf))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	return filepath.Join(dir, entries[0].Name())
}

// isolateReadEnvironment gives replay fresh lookup dirs.
// Not parallel-safe.
func isolateReadEnvironment(t *testing.T) (string, string) {
	t.Helper()

	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // os.UserConfigDir falls back to HOME on darwin

	configHome, err := os.UserConfigDir()
	require.NoError(t, err)

	globalDir := filepath.Join(configHome, "panix")
	require.NoError(t, os.MkdirAll(globalDir, 0o750))

	return workDir, globalDir
}

func writeReadFixture(t *testing.T, dir, name, content string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	return path
}

func requireNix(t *testing.T) {
	t.Helper()

	_, err := exec.LookPath("nix")
	if err != nil {
		t.Skip("requires nix on PATH")
	}
}

func requireBuiltinTheme(t *testing.T, conf *config.Config, name string) {
	t.Helper()

	assert.Equal(t, name, conf.Theme.Name)

	resolved, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, theme.SourceBuiltin, conf.Theme.Registry.Source(name))

	expected, ok := theme.NewRegistry().Build(name)
	require.True(t, ok)
	assert.Equal(t, expected, resolved)
}

//nolint:paralleltest // isolateReadEnvironment uses t.Chdir/t.Setenv.
func TestReadSnapshotUsesRecordedThemesFile(t *testing.T) {
	workDir, _ := isolateReadEnvironment(t)
	requireNix(t)

	const themesFile = "team.nix"

	writeReadFixture(t, workDir, themesFile, `{ themes.custom.status.ok.fg = "#31748f"; }`)
	path := writeSnapshot(t, t.TempDir(), newSnapshotConfig("custom", themesFile))

	conf, err := Read(path, nil)
	require.NoError(t, err)
	require.Equal(t, "custom", conf.Theme.Name)

	resolved, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, style.Color("#31748f"), resolved.Status.OK.Style.GetForeground())
	assert.Equal(t, themesFile, conf.Theme.Registry.Source("custom"))
}

//nolint:paralleltest // isolateReadEnvironment uses t.Chdir/t.Setenv.
func TestReadSnapshotOverridesOrDiscoversThemesFiles(t *testing.T) {
	workDir, globalDir := isolateReadEnvironment(t)
	requireNix(t)

	const (
		savedFile    = "team.nix"
		overrideFile = "override.nix"
		name         = "rose-pine"
	)

	writeReadFixture(t, globalDir, theme.ThemesFileName, `{
  themes.rose-pine.status.ok.fg = "#123456";
  themes.rose-pine.status.warning.fg = "#234567";
}`)
	writeReadFixture(t, workDir, savedFile, "{ themes.saved-only = {}; }")
	localFile := writeReadFixture(t, workDir, theme.ThemesFileName, `{ themes.rose-pine.status.ok.fg = "#345678"; }`)
	writeReadFixture(t, workDir, overrideFile, `{ themes.rose-pine.status.ok.fg = "#456789"; }`)

	tests := []struct {
		name       string
		saved      string
		override   *string
		wantSource string
		wantOK     style.Color
	}{
		{"nonempty override replaces saved path", savedFile, new(overrideFile), overrideFile, "#456789"},
		{"empty override restores discovery", savedFile, new(""), localFile, "#345678"},
		{"no saved path uses discovery", "", nil, localFile, "#345678"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeSnapshot(t, t.TempDir(), newSnapshotConfig(name, tt.saved))

			conf, err := Read(path, tt.override)
			require.NoError(t, err)
			assert.Equal(t, tt.saved, conf.Flags.Tui.ThemesFile, "the saved path remains metadata")
			require.Equal(t, name, conf.Theme.Name)

			resolved, ok := conf.ResolveTheme()
			require.True(t, ok)
			assert.Equal(t, tt.wantOK, resolved.Status.OK.Style.GetForeground())
			assert.Equal(t, style.Color("#234567"), resolved.Status.Warning.Style.GetForeground(), "inherits the global field")
			assert.Equal(t, tt.wantSource, conf.Theme.Registry.Source(name))
			assert.False(t, conf.Theme.Registry.Has("saved-only"))
		})
	}
}

//nolint:paralleltest // isolateReadEnvironment uses t.Chdir/t.Setenv.
func TestReadSnapshotThemeFallback(t *testing.T) {
	workDir, _ := isolateReadEnvironment(t)

	const invalid = "invalid.nix"

	writeReadFixture(t, workDir, invalid, "{ themes = [")
	tests := []struct {
		name       string
		recorded   string
		themesFile string
		want       string
	}{
		{name: "empty theme name", want: theme.DefaultName},
		{"unknown theme name", "custom", "", theme.DefaultName},
		{"unknown theme with missing file", "custom", "missing.nix", theme.DefaultName},
		{"built-in theme with invalid file", "rose-pine", invalid, "rose-pine"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.themesFile == invalid {
				requireNix(t)
			}

			path := writeSnapshot(t, t.TempDir(), newSnapshotConfig(tt.recorded, tt.themesFile))
			conf, err := Read(path, nil)
			require.NoError(t, err)
			requireBuiltinTheme(t, conf, tt.want)
		})
	}
}

func nixInvocationCanary(t *testing.T) string {
	t.Helper()

	canaryDir := t.TempDir()
	t.Setenv("PATH", canaryDir)
	marker := filepath.Join(canaryDir, "called")
	t.Setenv("PANIX_NIX_CANARY_MARKER", marker)

	canary := []byte("#!/bin/sh\n: > \"$PANIX_NIX_CANARY_MARKER\"\nexit 1\n")
	// Library lookup can invoke nix-store before evaluation reaches nix.
	for _, binary := range []string{"nix", "nix-store"} {
		require.NoError(t, os.WriteFile(filepath.Join(canaryDir, binary), canary, 0o700)) //nolint:gosec // The test canary must be executable.
	}

	return marker
}

//nolint:paralleltest // isolateReadEnvironment and nixInvocationCanary use t.Chdir/t.Setenv.
func TestReadSnapshotDoesNotEvaluateYAMLThemes(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		recorded string
		global   bool
	}{
		{name: "implicit local", file: legacyThemesFileName},
		{name: "implicit global", file: legacyThemesFileName, global: true},
		{name: "recorded explicit", file: "custom.yaml", recorded: "custom.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workDir, globalDir := isolateReadEnvironment(t)
			marker := nixInvocationCanary(t)

			dir := workDir
			if tt.global {
				dir = globalDir
			}

			writeReadFixture(t, dir, tt.file, customThemeYAML)
			path := writeSnapshot(t, t.TempDir(), newSnapshotConfig("custom", tt.recorded))

			conf, err := Read(path, nil)
			require.NoError(t, err)
			requireBuiltinTheme(t, conf, theme.DefaultName)
			assert.False(t, conf.Theme.Registry.Has("custom"))
			require.NoFileExists(t, marker, "YAML must not be evaluated")
		})
	}
}

// TestWriteDoesNotPersistTheme pins the snapshot shape: only the flags are
// persisted, not the resolved theme.
func TestWriteDoesNotPersistTheme(t *testing.T) {
	t.Parallel()

	conf := newSnapshotConfig("custom", "custom.nix")
	conf.Theme = config.Theme{Registry: theme.NewRegistry(), Name: theme.DefaultName}
	path := writeSnapshot(t, t.TempDir(), conf)

	data, err := os.ReadFile(path) //nolint:gosec // path is the test-produced snapshot
	require.NoError(t, err)

	var raw struct {
		Theme    jsontext.Value            `json:"theme"`
		Snapshot map[string]jsontext.Value `json:"snapshot"`
		Flags    struct {
			Tui struct {
				Theme      string `json:"theme"`
				ThemesFile string `json:"themesFile"`
			} `json:"tui"`
		} `json:"flags"`
	}
	require.NoError(t, json.Unmarshal(data, &raw))

	require.NotContains(t, raw.Snapshot, "theme", "snapshots must not carry a theme object")
	assert.Empty(t, raw.Theme, "the runtime theme is not a top-level field")
	assert.Equal(t, "custom", raw.Flags.Tui.Theme, "the theme name must remain in flags.tui.theme")
	assert.Equal(t, "custom.nix", raw.Flags.Tui.ThemesFile, "the file name must remain in flags.tui.themesFile")
}
