package theme

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// expectedBuiltinNames is the golden sorted list of all 34 built-in theme names.
var expectedBuiltinNames = []string{
	"ayu-dark",
	"ayu-light",
	"ayu-mirage",
	"catppuccin-frappe",
	"catppuccin-latte",
	"catppuccin-macchiato",
	"catppuccin-mocha",
	"dracula",
	"everforest-dark",
	"everforest-light",
	"github-dark",
	"github-light",
	"gruvbox-dark",
	"gruvbox-light",
	"kanagawa-dragon",
	"kanagawa-lotus",
	"kanagawa-wave",
	"material-darker",
	"material-oceanic",
	"material-palenight",
	"monokai-classic",
	"nord",
	"one-dark",
	"panix",
	"rose-pine",
	"rose-pine-dawn",
	"rose-pine-moon",
	"solarized-dark",
	"solarized-light",
	"synthwave-84",
	"tokyonight-day",
	"tokyonight-moon",
	"tokyonight-night",
	"tokyonight-storm",
}

// sortedBuiltinNamesPlus returns the golden built-in names plus extra user theme
// names, sorted.
func sortedBuiltinNamesPlus(extra ...string) []string {
	names := append(slices.Clone(expectedBuiltinNames), extra...)
	slices.Sort(names)

	return names
}

func TestBuiltinThemeNames(t *testing.T) {
	t.Parallel()

	names := NewRegistry().Names()

	assert.Equal(t, expectedBuiltinNames, names)

	for idx := 1; idx < len(names); idx++ {
		assert.Less(t, names[idx-1], names[idx], "names must be unique and sorted: %q vs %q", names[idx-1], names[idx])
	}
}

func TestRegistryUserThemeShadowsBuiltin(t *testing.T) {
	t.Parallel()
	requireNix(t)

	path := writeNixThemesFile(t, `{
  themes.panix.status.ok.fg = "#123456";
  themes.custom.chars.phaseArrow = "=>";
}`)

	reg := NewRegistry()
	untouched := NewRegistry()

	require.NoError(t, reg.loadThemesFiles(path, ""))

	assert.Equal(t, sortedBuiltinNamesPlus("custom"), reg.Names(), "names must be sorted and deduped")

	scheme, ok := reg.Build("panix")
	require.True(t, ok)
	assert.Equal(t, style.Color("#123456"), scheme.Status.OK.Style.GetForeground(), "user theme must shadow the built-in")
	assert.Equal(t, "builtin", reg.Source("rose-pine"))
	assert.Equal(t, path, reg.Source("panix"), "shadowing theme provenance is the user file")
	assert.Equal(t, path, reg.Source("custom"))

	custom, ok := reg.Build("custom")
	require.True(t, ok)
	assert.Equal(t, style.Color("#50FA7B"), custom.Status.OK.Style.GetForeground(), "partial themes inherit the embedded default, not its user shadow")
	assert.False(t, untouched.Has("custom"), "user entries must stay in the registry that loaded them")
	assert.Equal(t, SourceBuiltin, untouched.Source(DefaultName), "built-in provenance in another registry must not change")
}

func TestRegistryPreservesLiteralThemeNames(t *testing.T) {
	t.Parallel()
	requireNix(t)

	path := writeNixThemesFile(t, `{
  themes.__toString.chars.phaseArrow = "->";
  themes.outPath.chars.phaseArrow = ">>";
}`)

	reg := NewRegistry()
	require.NoError(t, reg.loadThemesFiles(path, ""))
	assert.Equal(t, sortedBuiltinNamesPlus("__toString", "outPath"), reg.Names())
}

func TestRegistryBuildUnknownName(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()

	scheme, ok := reg.Build("does-not-exist")

	assert.False(t, ok)
	assert.Nil(t, scheme)
	assert.Empty(t, reg.Source("does-not-exist"))
}

func TestRegistryBuildPanixMatchesDefault(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()

	scheme, ok := reg.Build("panix")
	require.True(t, ok)

	assert.Equal(t, DefaultTheme(), scheme)
}

func TestRegistryBuildIsAlwaysFresh(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()

	first, ok := reg.Build("panix")
	require.True(t, ok)

	second, ok := reg.Build("panix")
	require.True(t, ok)

	assert.NotSame(t, first, second)

	require.NotNil(t, first.PhaseStatus.Pill.Bold)

	first.Spinner.Frames[0] = "X"
	first.Spinner.FrameBytes[0][0] = 'X'
	*first.PhaseStatus.Pill.Bold = false

	third, ok := reg.Build("panix")
	require.True(t, ok)

	other, ok := NewRegistry().Build("panix")
	require.True(t, ok)

	for _, theme := range []*Theme{second, third, other, DefaultTheme()} {
		assert.Equal(t, "⣾", theme.Spinner.Frames[0], "each theme must own its raw frames")
		assert.Equal(t, []byte("⣾"), theme.Spinner.FrameBytes[0], "each theme must own its derived frames")
		assert.Equal(t, new(true), theme.PhaseStatus.Pill.Bold, "each theme must own its bold pointer")
	}
}

func TestRegistryBuildPartialMergesOntoDefault(t *testing.T) {
	t.Parallel()
	requireNix(t)

	path := writeNixThemesFile(t, `{ themes.custom.status.ok.fg = "#31748f"; }`)

	reg := NewRegistry()
	require.NoError(t, reg.loadThemesFiles(path, ""))

	scheme, ok := reg.Build("custom")
	require.True(t, ok)

	assert.Equal(t, style.Color("#31748f"), scheme.Status.OK.Style.GetForeground(), "set color must win")
	assert.Equal(t, style.Color("#FFB86C"), scheme.Status.Warning.Style.GetForeground(), "unset colors must inherit the default theme")
	assert.Equal(t, "✅", scheme.Status.Icons.OK, "glyphs must inherit the default theme")
	assert.Equal(t, DefaultTheme().Spinner, scheme.Spinner, "spinner must inherit the default theme")
}

func TestRegistryLoadThemesFileInvalidFails(t *testing.T) {
	t.Parallel()
	requireNix(t)

	path := writeNixThemesFile(t, "{ themes = [")

	reg := NewRegistry()
	err := reg.loadThemesFiles(path, "")

	require.Error(t, err, "an invalid themes file is a hard error")
	assert.Contains(t, err.Error(), strconv.Quote(path))
	require.ErrorContains(t, err, "syntax error")
	assert.Equal(t, NewRegistry().Names(), reg.Names(), "a failed load must not extend the registry")
}

func TestRegistryLoadThemesFileMissingFails(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "missing-themes.nix")

	reg := NewRegistry()
	err := reg.loadThemesFiles(missing, "")

	require.Error(t, err, "a missing themes file is a hard error")
	assert.Contains(t, err.Error(), strconv.Quote(missing))
	assert.Equal(t, NewRegistry().Names(), reg.Names(), "a failed load must not extend the registry")
}

func requireNix(t *testing.T) {
	t.Helper()

	_, err := exec.LookPath("nix")
	if err != nil {
		t.Skip("requires nix on PATH")
	}
}

func writeNixThemesFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), ThemesFileName)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	return path
}
