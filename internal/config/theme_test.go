package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

const legacyThemesFileName = "panix-themes.yml"

// isolateThemeLookup points the invocation and user config directories at fresh
// locations. It returns the invocation dir and creates its global panix dir.
func isolateThemeLookup(t *testing.T) (string, string) {
	t.Helper()

	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // os.UserConfigDir falls back to HOME on darwin

	configDir, err := os.UserConfigDir()
	require.NoError(t, err)

	globalDir := filepath.Join(configDir, "panix")
	require.NoError(t, os.MkdirAll(globalDir, 0o750))

	return workDir, globalDir
}

func writeThemeFixture(t *testing.T, dir, name, content string) string {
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

// themeConfigArgs references the themes file by its configured path. The
// deployment config is always outside the invocation and themes directories.
func themeConfigArgs(t *testing.T, themesPath string) flags.Args {
	t.Helper()

	content := fmt.Sprintf(`{
  fleet.test.nixosConfigurations.test.machines.test.ssh.hostname = "127.0.0.1";
  flags.tui = { theme = "custom"; themesFile = %q; };
}`, themesPath)
	path := writeThemeFixture(t, t.TempDir(), "panix.nix", content)

	return flags.Args{Config: path}
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigUsesConfiguredThemesFile(t *testing.T) {
	requireNix(t)
	workDir, _ := isolateThemeLookup(t)

	const themesFile = "custom-themes.nix"

	writeThemeFixture(t, workDir, theme.ThemesFileName, "{ malformed implicit Nix ignored")
	writeThemeFixture(t, workDir, "theme-base.nix", `{ status.ok.fg = "#31748f"; }`)
	writeThemeFixture(t, workDir, themesFile, `
{ lib }: {
  themes.custom = lib.recursiveUpdate (import ./theme-base.nix) {
    phaseStatus = {
      pill = {
        bold = false;
        padX = 0;
      };
      running = [ "#c4a7e7" "#9ccfd8" ];
    };
    spinner.interval = "120ms";
  };
}
`)

	conf, err := LoadConfig(themeConfigArgs(t, themesFile), false)
	require.NoError(t, err)

	assert.Equal(t, "custom", conf.Theme.Name)
	require.NotNil(t, conf.Theme.Registry)
	assert.Equal(t, themesFile, conf.Theme.Registry.Source("custom"))

	resolved, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, style.Color("#31748f"), resolved.Status.OK.Style.GetForeground())
	assert.Equal(t, new(false), resolved.PhaseStatus.Pill.Bold)
	assert.Equal(t, new(0), resolved.PhaseStatus.Pill.PadX)
	assert.Equal(t, theme.ThemePair{"#c4a7e7", "#9ccfd8"}, resolved.PhaseStatus.Running)
	assert.Equal(t, 120*time.Millisecond, resolved.Spinner.Interval.Duration())
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigMergesGlobalAndLocalThemes(t *testing.T) {
	requireNix(t)

	for _, explicit := range []string{"", "custom.nix"} {
		localName := theme.ThemesFileName
		if explicit != "" {
			localName = explicit
		}

		t.Run(localName, func(t *testing.T) {
			workDir, globalDir := isolateThemeLookup(t)
			// Nix wins when both formats exist. Explicit Nix also disables
			// migration errors from the otherwise active implicit local slot.
			writeThemeFixture(t, workDir, legacyThemesFileName, "not read")
			writeThemeFixture(t, globalDir, legacyThemesFileName, "not read")
			globalPath := writeThemeFixture(t, globalDir, theme.ThemesFileName, `
{
  themes.global-only = {};
  themes.custom = {
    status.ok = { fg = "#98c379"; bold = true; padX = 4; };
    status.warning.fg = "#c4a7e7";
    chars.phaseArrow = "=>";
    spinner.interval = 130000000;
  };
}
`)
			localPath := writeThemeFixture(t, workDir, localName, `
{ themes.custom.status.ok = { fg = "#31748f"; bold = false; padX = 0; }; }
`)

			conf, err := LoadConfig(themeConfigArgs(t, explicit), false)
			require.NoError(t, err)

			resolved, ok := conf.ResolveTheme()
			require.True(t, ok)
			assert.Equal(t, style.Color("#31748f"), resolved.Status.OK.Style.GetForeground())
			assert.Equal(t, new(false), resolved.Status.OK.Bold)
			assert.Equal(t, new(0), resolved.Status.OK.PadX)
			assert.Equal(t, style.Color("#c4a7e7"), resolved.Status.Warning.Style.GetForeground())
			assert.Equal(t, []byte("=>"), resolved.Chars.PhaseArrowBytes)
			assert.Equal(t, 130*time.Millisecond, resolved.Spinner.Interval.Duration())
			assert.Equal(t, globalPath, conf.Theme.Registry.Source("global-only"))

			wantSource := localPath
			if explicit != "" {
				wantSource = explicit
			}

			assert.Equal(t, wantSource, conf.Theme.Registry.Source("custom"))
		})
	}
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigRejectsInvalidGlobalThemeEvenIfOverridden(t *testing.T) {
	requireNix(t)
	workDir, globalDir := isolateThemeLookup(t)
	globalPath := writeThemeFixture(t, globalDir, theme.ThemesFileName, `{ themes.custom.status.ok.fg = "#zzzzzz"; }`)
	localPath := writeThemeFixture(t, workDir, theme.ThemesFileName, `{ themes.custom.status.ok.fg = "#31748f"; }`)

	_, err := LoadConfig(themeConfigArgs(t, ""), false)
	require.ErrorContains(t, err, strconv.Quote(globalPath))
	require.ErrorContains(t, err, `theme "custom"`)
	require.ErrorContains(t, err, "status.ok.fg")
	assert.NotContains(t, err.Error(), strconv.Quote(localPath))
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigRejectsInvalidNixThemes(t *testing.T) {
	requireNix(t)
	workDir, _ := isolateThemeLookup(t)
	args := themeConfigArgs(t, "")

	tests := []struct {
		name string
		nix  string
		want string
	}{
		{"Nix syntax error", "{ themes = [", "syntax error"},
		{"missing themes", "{}", "no themes"},
		{"unexpected top-level key", `{
  themes = {};
  typo = true;
}`, `unknown object member name "typo"`},
		{"themes must be an attrset", "{ themes = []; }", "unmarshal JSON array"},
		{"theme must be an attrset", "{ themes.custom = 123; }", "unmarshal JSON number"},
		{"null is not a theme", "{ themes.custom = null; }", `theme "custom": expected a theme attrset, not null`},
		{"unknown field", "{ themes.custom.status.ok.typo = true; }", `unknown object member name "typo"`},
		{"legacy snake_case field", "{ themes.custom.phase_status = {}; }", `unknown object member name "phase_status"`},
		{"quoted bool", `{ themes.custom.status.ok.bold = "false"; }`, "unmarshal JSON string into Go bool"},
		{"null pair", "{ themes.custom.phaseStatus.running = null; }", "exactly two color strings"},
		{"null color", `{ themes.custom.phaseStatus.running = [ "#c4a7e7" null ]; }`, "exactly two color strings"},
		{"empty pair", "{ themes.custom.phaseStatus.running = []; }", "exactly two color strings"},
		{"short pair", `{ themes.custom.phaseStatus.running = [ "#c4a7e7" ]; }`, "exactly two color strings"},
		{"long pair", `{ themes.custom.phaseStatus.running = [ "#c4a7e7" "#9ccfd8" "#121212" ]; }`, "exactly two color strings"},
		{"invalid duration", `{ themes.custom.spinner.interval = "banana"; }`, `invalid duration "banana"`},
		{"fractional duration", "{ themes.custom.spinner.interval = 10000000.5; }", "integer of nanoseconds"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeThemeFixture(t, workDir, theme.ThemesFileName, tt.nix)

			_, err := LoadConfig(args, false)
			require.ErrorContains(t, err, strconv.Quote(path))
			require.ErrorContains(t, err, tt.want)
		})
	}
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigThemesConfineImportsToResolvedFileDirectory(t *testing.T) {
	requireNix(t)
	workDir, globalDir := isolateThemeLookup(t)
	targetDir := t.TempDir()
	targetPath := writeThemeFixture(t, targetDir, "colors.nix", `{ themes.custom.status.ok.fg = import ./accent.nix; }`)
	writeThemeFixture(t, targetDir, "accent.nix", `"#31748f"`)

	localPath := filepath.Join(workDir, theme.ThemesFileName)
	require.NoError(t, os.Symlink(targetPath, localPath))

	args := themeConfigArgs(t, "")
	conf, err := LoadConfig(args, false)
	require.NoError(t, err)

	resolved, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, style.Color("#31748f"), resolved.Status.OK.Style.GetForeground())
	assert.Equal(t, localPath, conf.Theme.Registry.Source("custom"))

	writeThemeFixture(t, globalDir, theme.ThemesFileName, "{ themes.global-only = {}; }")

	// Even after evaluating a project and a global themes file, the local
	// themes evaluation must not inherit either root or the symlink location.
	for _, forbiddenDir := range []string{workDir, filepath.Dir(args.Config), globalDir} {
		accentPath := writeThemeFixture(t, forbiddenDir, "accent.nix", `"#c4a7e7"`)
		expr := fmt.Sprintf(`{ themes.custom.status.ok.fg = import (/. + %q); }`, accentPath)
		writeThemeFixture(t, targetDir, "colors.nix", expr)

		_, err = LoadConfig(args, false)
		require.ErrorContains(t, err, strconv.Quote(localPath))
		require.ErrorContains(t, err, "forbidden in restricted mode", "read from %s", forbiddenDir)
	}
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigRejectsLegacyThemes(t *testing.T) {
	requireNix(t)

	for _, slot := range []string{"implicit local", "implicit global", "implicit yaml", "explicit yaml", "explicit yml"} {
		t.Run(slot, func(t *testing.T) {
			workDir, globalDir := isolateThemeLookup(t)

			var explicit, path string

			switch slot {
			case "implicit local":
				path = writeThemeFixture(t, workDir, legacyThemesFileName, "themes: {}")
			case "implicit global":
				path = writeThemeFixture(t, globalDir, legacyThemesFileName, "themes: {}")
				explicit = writeThemeFixture(t, workDir, "custom.nix", "{ themes.custom = {}; }")
			case "implicit yaml":
				path = writeThemeFixture(t, workDir, "panix-themes.yaml", "themes: {}")
			case "explicit yaml":
				explicit = "custom.yaml"
				path = explicit
			case "explicit yml":
				explicit = writeThemeFixture(t, workDir, "custom.yml", "themes: {}")
				path = explicit
			}

			_, err := LoadConfig(themeConfigArgs(t, explicit), false)
			require.ErrorContains(t, err, strconv.Quote(path))
			require.ErrorContains(t, err, "use a Nix themes file such as "+theme.ThemesFileName)
			require.ErrorContains(t, err, "see the Panix release notes")
		})
	}
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestLoadConfigFailsForMissingConfiguredThemesFile(t *testing.T) {
	requireNix(t)
	workDir, _ := isolateThemeLookup(t)
	writeThemeFixture(t, workDir, theme.ThemesFileName, "{ themes.custom = {}; }")
	missingPath := filepath.Join(workDir, "missing-themes.nix")

	_, err := LoadConfig(themeConfigArgs(t, missingPath), false)
	require.ErrorContains(t, err, "failed to load user themes")
	require.ErrorContains(t, err, strconv.Quote(missingPath))
}

//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestResolveThemeRejectsInvalidName(t *testing.T) {
	isolateThemeLookup(t)

	conf := &Config{}
	require.ErrorContains(t, conf.resolveTheme(), "theme name must not be empty")

	conf.Flags.Tui.Theme = "does-not-exist"
	err := conf.resolveTheme()
	require.ErrorContains(t, err, `unknown theme "does-not-exist"`)
	require.ErrorContains(t, err, "rose-pine")
	require.ErrorContains(t, err, "panix")

	_, ok := conf.ResolveTheme()
	assert.False(t, ok)
}

// TestConfigHoldsOnlyRegistryAndName pins that ResolveTheme derives the
// resolved theme on use, so it is never cached under the old name.
//
//nolint:paralleltest // isolateThemeLookup uses t.Chdir/t.Setenv.
func TestConfigHoldsOnlyRegistryAndName(t *testing.T) {
	isolateThemeLookup(t)

	conf := &Config{}
	conf.Flags.Tui.Theme = "rose-pine"
	require.NoError(t, conf.resolveTheme())

	assert.Equal(t, "rose-pine", conf.Theme.Name)
	require.NotNil(t, conf.Theme.Registry)
	assert.Equal(t, theme.SourceBuiltin, conf.Theme.Registry.Source("rose-pine"))

	expected, ok := conf.Theme.Registry.Build(conf.Theme.Name)
	require.True(t, ok)

	resolved, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, expected, resolved, "ResolveTheme must build from the registry and name")

	conf.Theme.Name = "panix"

	panix, ok := conf.ResolveTheme()
	require.True(t, ok)
	assert.Equal(t, theme.DefaultTheme(), panix)
	assert.NotEqual(t, resolved, panix)
}

func TestResolveThemeWithoutRegistry(t *testing.T) {
	t.Parallel()

	conf := &Config{}

	theme, ok := conf.ResolveTheme()
	assert.False(t, ok)
	assert.Nil(t, theme)
}
