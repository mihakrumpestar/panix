package theme

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

//nolint:funlen // Table checks the filesystem entry types separately.
func TestResolveThemesFilesRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		localFile  bool
		localDir   bool
		localFIFO  bool
		globalFile bool
		wantLocal  bool
		wantGlobal bool
	}{
		{name: "local and global both returned when both present", localFile: true, globalFile: true, wantLocal: true, wantGlobal: true},
		{name: "global file returned when no local", globalFile: true, wantGlobal: true},
		{name: "nothing found yields two empty paths"},
		{name: "local file returned when no global", localFile: true, wantLocal: true},
		{name: "local directory is ignored", localDir: true, globalFile: true, wantGlobal: true},
		{name: "local directory alone yields two empty paths", localDir: true},
		{name: "local FIFO is ignored", localFIFO: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			workDir := t.TempDir()
			configDir := t.TempDir()

			if tt.localFile {
				require.NoError(t, os.WriteFile(filepath.Join(workDir, ThemesFileName), []byte("{ themes = {}; }"), 0o600))
			}

			if tt.localDir {
				require.NoError(t, os.Mkdir(filepath.Join(workDir, ThemesFileName), 0o750))
			}

			if tt.localFIFO {
				require.NoError(t, syscall.Mkfifo(filepath.Join(workDir, ThemesFileName), 0o600))
			}

			if tt.globalFile {
				globalDir := filepath.Join(configDir, "panix")
				require.NoError(t, os.MkdirAll(globalDir, 0o750))
				require.NoError(t, os.WriteFile(filepath.Join(globalDir, ThemesFileName), []byte("{ themes = {}; }"), 0o600))
			}

			local, global, err := resolveThemeSlots(workDir, configDir, "")
			require.NoError(t, err)

			wantLocalPath, wantGlobalPath := "", ""

			if tt.wantLocal {
				wantLocalPath = filepath.Join(workDir, ThemesFileName)
			}

			if tt.wantGlobal {
				wantGlobalPath = filepath.Join(configDir, "panix", ThemesFileName)
			}

			assert.Equal(t, wantLocalPath, local)
			assert.Equal(t, wantGlobalPath, global)
		})
	}
}

// TestResolveThemesFilesExplicitPath pins the explicit-path rule: a configured path
// replaces the implicit local slot, must be an existing regular file and never
// falls back to ./panix-themes.nix, while the global slot is unchanged.
//
//nolint:funlen // single resolution table with fixtures
func TestResolveThemesFilesExplicitPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		explicitFile bool
		explicitDir  bool
		explicitFIFO bool
		implicitFile bool
		globalFile   bool
		wantLocal    bool
		wantGlobal   bool
		wantErr      bool
	}{
		{
			name:         "explicit file wins over the implicit local file",
			explicitFile: true,
			implicitFile: true,
			wantLocal:    true,
		},
		{
			name:         "explicit file is used without an implicit file",
			explicitFile: true,
			wantLocal:    true,
		},
		{
			name:         "explicit file keeps the global candidate unchanged",
			explicitFile: true,
			globalFile:   true,
			wantLocal:    true,
			wantGlobal:   true,
		},
		{
			name:    "missing explicit file is an error",
			wantErr: true,
		},
		{
			name:        "explicit directory is an error",
			explicitDir: true,
			wantErr:     true,
		},
		{
			name:         "explicit FIFO is an error",
			explicitFIFO: true,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			workDir := t.TempDir()
			configDir := t.TempDir()
			explicitPath := filepath.Join(workDir, "custom-themes.nix")

			if tt.explicitFile {
				require.NoError(t, os.WriteFile(explicitPath, []byte("{ themes = {}; }"), 0o600))
			}

			if tt.explicitDir {
				require.NoError(t, os.Mkdir(explicitPath, 0o750))
			}

			if tt.explicitFIFO {
				require.NoError(t, syscall.Mkfifo(explicitPath, 0o600))
			}

			if tt.implicitFile {
				require.NoError(t, os.WriteFile(filepath.Join(workDir, ThemesFileName), []byte("{ themes = {}; }"), 0o600))
			}

			if tt.globalFile {
				globalDir := filepath.Join(configDir, "panix")
				require.NoError(t, os.MkdirAll(globalDir, 0o750))
				require.NoError(t, os.WriteFile(filepath.Join(globalDir, ThemesFileName), []byte("{ themes = {}; }"), 0o600))
			}

			local, global, err := resolveThemeSlots(workDir, configDir, explicitPath)

			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), strconv.Quote(explicitPath), "the error must name the explicit path")
				assert.Empty(t, local)
				assert.Empty(t, global)

				return
			}

			require.NoError(t, err)

			wantLocal := ""
			if tt.wantLocal {
				wantLocal = explicitPath
			}

			wantGlobal := ""
			if tt.wantGlobal {
				wantGlobal = filepath.Join(configDir, "panix", ThemesFileName)
			}

			assert.Equal(t, wantLocal, local)
			assert.Equal(t, wantGlobal, global)
		})
	}
}

func TestDecodeNixThemesRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "null themes attrset",
			content: `{"themes":null}`,
			wantErr: "no themes",
		},
		{
			name:    "unknown top-level key",
			content: `{"themes":{},"other":{}}`,
			wantErr: `unknown object member name "other"`,
		},
		{
			name:    "unknown theme field",
			content: `{"themes":{"custom":{"nope":1}}}`,
			wantErr: `unknown object member name "nope"`,
		},
		{
			name:    "legacy snake_case section",
			content: `{"themes":{"custom":{"phase_status":{}}}}`,
			wantErr: `unknown object member name "phase_status"`,
		},
		{
			name:    "legacy snake_case padding",
			content: `{"themes":{"custom":{"header":{"title":{"pad_x":0}}}}}`,
			wantErr: `unknown object member name "pad_x"`,
		},
		{
			name:    "legacy snake_case glyph",
			content: `{"themes":{"custom":{"chars":{"phase_arrow":"->"}}}}`,
			wantErr: `unknown object member name "phase_arrow"`,
		},
		{
			name:    "incorrect glyph casing",
			content: `{"themes":{"custom":{"chars":{"phasearrow":"->"}}}}`,
			wantErr: `unknown object member name "phasearrow"`,
		},
		{
			name:    "invalid spinner interval",
			content: `{"themes":{"custom":{"spinner":{"interval":"banana"}}}}`,
			wantErr: `invalid duration "banana"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			themes, err := decodeNixThemes(ThemesFileName, []byte(tt.content))

			require.ErrorContains(t, err, strconv.Quote(ThemesFileName))
			require.ErrorContains(t, err, tt.wantErr)
			assert.Nil(t, themes)
		})
	}
}

func TestDecodeNixThemesValues(t *testing.T) {
	t.Parallel()

	const name = "Studio_Theme-v2"

	themes, err := decodeNixThemes(ThemesFileName, []byte(`{
  "themes": {
    "Studio_Theme-v2": {
      "status": {"ok":{"fg":"#31748f","bold":false}},
      "phaseStatus": {"running":["#c4a7e7","#9ccfd8"],"pill":{"padX":0,"padY":2}},
      "spinner": {"frames":["|","/"],"interval":"120ms"},
      "chars": {"phaseArrow":"->"},
      "notification": {"defaultFgColor":"139"},
      "outputType": {"color":"#f6c177"}
    }
  }
}`))
	require.NoError(t, err)
	require.Contains(t, themes, name)

	theme := themes[name]

	assert.Equal(t, style.Color("#31748f"), theme.Status.OK.Fg)
	require.NotNil(t, theme.Status.OK.Bold)
	assert.False(t, *theme.Status.OK.Bold, "deliberate false must survive decoding")
	assert.Equal(t, ThemePair{"#c4a7e7", "#9ccfd8"}, theme.PhaseStatus.Running)
	assert.Equal(t, new(0), theme.PhaseStatus.Pill.PadX, "deliberate zero must survive decoding")
	assert.Equal(t, new(2), theme.PhaseStatus.Pill.PadY)
	assert.Equal(t, []string{"|", "/"}, theme.Spinner.Frames)
	assert.Equal(t, 120*time.Millisecond, theme.Spinner.Interval.Duration())
	assert.Equal(t, "->", theme.Chars.PhaseArrow)
	assert.Equal(t, style.Color("139"), theme.Notification.DefaultFgColor)
	assert.Equal(t, style.Color("#f6c177"), theme.OutputType.Color)
}

// TestResolveThemesFilesBestEffortWithoutHome proves theme lookup never fails just
// because the user config directory is unavailable: built-ins and absolute
// explicit paths still work, and the global candidate is simply empty.
//
//nolint:paralleltest // t.Setenv/t.Chdir are not parallel-safe
func TestResolveThemesFilesBestEffortWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	workDir := t.TempDir()
	t.Chdir(workDir)

	local, global, err := resolveThemesFiles("")
	require.NoError(t, err, "an unavailable user config dir is not fatal")
	assert.Empty(t, global)
	assert.Empty(t, local, "no implicit local file exists")

	reg := NewRegistry()
	require.NoError(t, reg.LoadUserThemes(""))
	assert.Equal(t, NewRegistry().Names(), reg.Names(), "built-in themes remain available")

	explicitPath := filepath.Join(workDir, "custom-themes.nix")
	require.NoError(t, os.WriteFile(explicitPath, []byte("{ themes.custom = {}; }"), 0o600))

	local, global, err = resolveThemesFiles(explicitPath)
	require.NoError(t, err, "an absolute explicit path needs no user config dir")
	assert.Equal(t, explicitPath, local)
	assert.Empty(t, global)
}

// TestResolveThemesFilesEmptyDirectories pins the pure rule: an empty working or
// config directory disables only the candidate that needs it.
func TestResolveThemesFilesEmptyDirectories(t *testing.T) {
	t.Parallel()

	local, global, err := resolveThemeSlots("", "", "")
	require.NoError(t, err)
	assert.Empty(t, local)
	assert.Empty(t, global)
}

// TestLoadThemesFilesMergePrecedence is the merge semantics table for the layered
// global and local themes files: local values win field by field, unset local
// fields inherit from the global theme and fields unset in both inherit from the
// default theme. Provenance follows the same precedence.
//
//nolint:funlen // large merge precedence table
func TestLoadThemesFilesMergePrecedence(t *testing.T) {
	t.Parallel()
	requireNix(t)

	defaultScheme := DefaultTheme()

	tests := []struct {
		name          string
		globalThemes  string
		localThemes   string
		wantName      string
		wantLocalFile bool
		check         func(t *testing.T, scheme *Theme)
	}{
		{
			name: "theme only in global is available unchanged",
			globalThemes: `{
  themes."Studio_Theme-v2".status.ok.fg = "#98c379";
  themes."Studio_Theme-v2".chars.phaseArrow = "=>";
}`,
			localThemes:   "{ themes = {}; }",
			wantName:      "Studio_Theme-v2",
			wantLocalFile: false,
			check: func(t *testing.T, scheme *Theme) {
				t.Helper()

				assert.Equal(t, style.Color("#98c379"), scheme.Status.OK.Style.GetForeground())
				assert.Equal(t, "=>", scheme.Chars.PhaseArrow)
				assert.Equal(t, defaultScheme.Status.Warning.Style.GetForeground(), scheme.Status.Warning.Style.GetForeground(),
					"unset fields must inherit from the default theme")
			},
		},
		{
			name:          "theme only in local is available unchanged",
			globalThemes:  "{ themes = {}; }",
			localThemes:   `{ themes.work.status.ok.fg = "#31748f"; }`,
			wantName:      "work",
			wantLocalFile: true,
			check: func(t *testing.T, scheme *Theme) {
				t.Helper()

				assert.Equal(t, style.Color("#31748f"), scheme.Status.OK.Style.GetForeground())
				assert.Equal(t, defaultScheme.Status.Warning.Style.GetForeground(), scheme.Status.Warning.Style.GetForeground(),
					"unset fields must inherit from the default theme")
			},
		},
		{
			name: "local field wins over global, unset local fields inherit global",
			globalThemes: `{
  themes.work.status.ok.fg = "#98c379";
  themes.work.status.warning.fg = "#c4a7e7";
  themes.work.chars.phaseArrow = "=>";
}`,
			localThemes:   `{ themes.work.status.ok.fg = "#31748f"; }`,
			wantName:      "work",
			wantLocalFile: true,
			check: func(t *testing.T, scheme *Theme) {
				t.Helper()

				assert.Equal(t, style.Color("#31748f"), scheme.Status.OK.Style.GetForeground(), "local-set field must win")
				assert.Equal(t, style.Color("#c4a7e7"), scheme.Status.Warning.Style.GetForeground(), "local-unset field must inherit from the global theme")
				assert.Equal(t, "=>", scheme.Chars.PhaseArrow, "local-unset field must inherit from the global theme")
				assert.Equal(t, defaultScheme.Status.Failed.Style.GetForeground(), scheme.Status.Failed.Style.GetForeground(),
					"fields unset in both files must inherit from the default theme")
			},
		},
		{
			name: "local full redefine behaves like shadowing",
			globalThemes: `{
  themes.work.status.ok.fg = "#98c379";
  themes.work.status.warning.fg = "#c4a7e7";
}`,
			localThemes: `{
  themes.work.status.ok.fg = "#31748f";
  themes.work.status.warning.fg = "#123456";
}`,
			wantName:      "work",
			wantLocalFile: true,
			check: func(t *testing.T, scheme *Theme) {
				t.Helper()

				assert.Equal(t, style.Color("#31748f"), scheme.Status.OK.Style.GetForeground())
				assert.Equal(t, style.Color("#123456"), scheme.Status.Warning.Style.GetForeground())
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			globalPath := writeNixThemesFile(t, tt.globalThemes)
			localPath := writeNixThemesFile(t, tt.localThemes)

			reg := NewRegistry()
			require.NoError(t, reg.loadThemesFiles(localPath, globalPath))

			scheme, ok := reg.Build(tt.wantName)
			require.True(t, ok, "merged theme must be available")

			tt.check(t, scheme)

			wantSource := globalPath
			if tt.wantLocalFile {
				wantSource = localPath
			}

			assert.Equal(t, wantSource, reg.Source(tt.wantName), "provenance is the highest precedence contributor")
		})
	}
}

// TestLoadThemesFilesFullRedefineMatchesShadowing proves that a local theme which
// redefines every global field yields exactly the scheme of the local file alone.
func TestLoadThemesFilesFullRedefineMatchesShadowing(t *testing.T) {
	t.Parallel()
	requireNix(t)

	globalPath := writeNixThemesFile(t, `{
  themes.work.status.ok.fg = "#98c379";
  themes.work.status.warning.fg = "#c4a7e7";
  themes.work.chars.phaseArrow = "=>";
}`)
	localPath := writeNixThemesFile(t, `{
  themes.work.status.ok.fg = "#31748f";
  themes.work.status.warning.fg = "#123456";
  themes.work.chars.phaseArrow = "->";
}`)

	merged := NewRegistry()
	require.NoError(t, merged.loadThemesFiles(localPath, globalPath))

	mergedScheme, ok := merged.Build("work")
	require.True(t, ok)

	localOnly := NewRegistry()
	require.NoError(t, localOnly.loadThemesFiles(localPath, ""))

	localScheme, ok := localOnly.Build("work")
	require.True(t, ok)

	assert.Equal(t, localScheme, mergedScheme, "a local theme redefining every global field behaves like shadowing")
}

// TestLoadThemesFilesBrokenFileFails proves a broken themes file in either layer is
// an error naming the file. The global file is evaluated first, so with both
// broken the error names the global file.
func TestLoadThemesFilesBrokenFileFails(t *testing.T) {
	t.Parallel()
	requireNix(t)

	const (
		goodGlobal = "{ themes.global-theme = {}; }"
		goodLocal  = "{ themes.local-theme = {}; }"
		broken     = "{ themes = ["
	)

	tests := []struct {
		name         string
		brokenGlobal bool
		brokenLocal  bool
	}{
		{name: "broken global fails despite a good local", brokenGlobal: true},
		{name: "broken local fails despite a good global", brokenLocal: true},
		{name: "both broken fail on the global file first", brokenGlobal: true, brokenLocal: true},
		{name: "both clean load fine"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			globalContent, localContent := goodGlobal, goodLocal
			if tt.brokenGlobal {
				globalContent = broken
			}

			if tt.brokenLocal {
				localContent = broken
			}

			globalPath := writeNixThemesFile(t, globalContent)
			localPath := writeNixThemesFile(t, localContent)

			reg := NewRegistry()
			err := reg.loadThemesFiles(localPath, globalPath)

			switch {
			case tt.brokenGlobal:
				require.ErrorContains(t, err, strconv.Quote(globalPath))
			case tt.brokenLocal:
				require.ErrorContains(t, err, strconv.Quote(localPath))
			default:
				require.NoError(t, err)
				assert.Equal(t, sortedBuiltinNamesPlus("global-theme", "local-theme"), reg.Names())
			}

			if err != nil {
				require.ErrorContains(t, err, "syntax error")
				assert.Equal(t, NewRegistry().Names(), reg.Names(), "a failed load must not extend the registry")
			}
		})
	}
}

// TestLoadThemesFilesValidateBeforeMerge proves every parsed theme is validated
// before the merge: garbage in one file fails even when the other overrides it.
func TestLoadThemesFilesValidateBeforeMerge(t *testing.T) {
	t.Parallel()
	requireNix(t)

	globalPath := writeNixThemesFile(t, `{ themes.work.status.ok.fg = "#zzzzzz"; }`)
	localPath := writeNixThemesFile(t, `{ themes.work.status.ok.fg = "#31748f"; }`)

	reg := NewRegistry()
	err := reg.loadThemesFiles(localPath, globalPath)

	require.Error(t, err, "an invalid field must fail even when the local file overrides it")
	assert.Contains(t, err.Error(), strconv.Quote(globalPath))
	assert.Contains(t, err.Error(), `theme "work"`)
	assert.Contains(t, err.Error(), "status.ok.fg")
	assert.Equal(t, NewRegistry().Names(), reg.Names())
}
