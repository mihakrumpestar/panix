package theme

import (
	"reflect"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// clearDerived returns a copy of v with every derived field zeroed, so
// the serializable projection can be compared to a struct literal.
func clearDerived[T any](v T) T {
	clearDerivedValue(reflect.ValueOf(&v).Elem())

	return v
}

func clearDerivedValue(value reflect.Value) {
	switch value.Kind() {
	case reflect.Struct:
		typ := value.Type()
		for index := range value.NumField() {
			if isDerived(typ.Field(index)) {
				value.Field(index).SetZero()

				continue
			}

			if value.Field(index).CanSet() {
				clearDerivedValue(value.Field(index))
			}
		}
	case reflect.Pointer:
		if !value.IsNil() {
			clearDerivedValue(value.Elem())
		}
	default:
	}
}

// TestDefaultThemeMatchesLegacyGolden pins the resolved values of the legacy
// hard-coded DefaultTheme for both default theme entry points.
func TestDefaultThemeMatchesLegacyGolden(t *testing.T) {
	t.Parallel()

	assertLegacyResolvedTheme(t, DefaultTheme(), "DefaultTheme")

	theme := defaultTheme()

	assertLegacyResolvedTheme(t, &theme, "defaultTheme")
}

func TestThemeStyleDerive(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		theme    ThemeStyle
		expected style.Style
	}{
		{
			name:     "empty style",
			theme:    ThemeStyle{},
			expected: style.NewStyle(),
		},
		{
			name:     "foreground only",
			theme:    ThemeStyle{Fg: "#F8F8F2"},
			expected: style.NewStyle().Foreground(style.Color("#F8F8F2")),
		},
		{
			name:     "background only",
			theme:    ThemeStyle{Bg: "#3B3258"},
			expected: style.NewStyle().Background(style.Color("#3B3258")),
		},
		{
			name:     "bold true",
			theme:    ThemeStyle{Fg: "#00ADD8", Bold: new(true)},
			expected: style.NewStyle().Foreground(style.Color("#00ADD8")).Bold(true),
		},
		{
			name:     "explicit bold false renders not bold",
			theme:    ThemeStyle{Fg: "#00ADD8", Bold: new(false)},
			expected: style.NewStyle().Foreground(style.Color("#00ADD8")),
		},
		{
			name:     "foreground and background",
			theme:    ThemeStyle{Fg: "#FFFFFF", Bg: "#BD93F9"},
			expected: style.NewStyle().Foreground(style.Color("#FFFFFF")).Background(style.Color("#BD93F9")),
		},
		{
			name:     "padding",
			theme:    ThemeStyle{Fg: "#FFFFFF", Bold: new(true), PadY: new(0), PadX: new(1)},
			expected: style.NewStyle().Foreground(style.Color("#FFFFFF")).Bold(true).Padding(0, 1),
		},
		{
			name:     "invalid color renders uncolored",
			theme:    ThemeStyle{Fg: "#zzzzzz", Bg: "999"},
			expected: style.NewStyle(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.expected, tt.theme.derive().Style)
		})
	}
}

// TestThemeStyleDerivePaddingOneSided pins that a style with only one padding side
// set treats the other side as zero.
func TestThemeStyleDerivePaddingOneSided(t *testing.T) {
	t.Parallel()

	assert.Equal(t, style.NewStyle().Padding(0, 2), (ThemeStyle{PadX: new(2)}).derive().Style)
}

// TestBuildBorderFallbacks pins the derivation fallback order: a known region
// preset wins, an unknown name falls back to the region default, and an unknown
// name plus fallback degrade to sharp.
func TestBuildBorderFallbacks(t *testing.T) {
	t.Parallel()

	assert.Equal(t, style.RoundedBorder(), buildBorder("rounded", "sharp"), "a known region name wins")
	assert.Equal(t, style.NormalBorder(), buildBorder("no-such-preset", "sharp"), "an unknown name falls back to the region default")
	assert.Equal(t, style.NormalBorder(), buildBorder("no-such-preset", "also-missing"), "an unknown name and fallback degrade to the sharp preset")
}

func TestBuildFramesAreFreshBytes(t *testing.T) {
	t.Parallel()

	frames := []string{"⣾", "⣽"}

	built := buildFrames(frames)

	require.Len(t, built, 2)
	assert.Equal(t, []byte("⣾"), built[0])

	built[0][0] = 'x'

	assert.Equal(t, "⣾", frames[0], "built frames must not alias the theme strings")
}

// assertLegacyResolvedTheme pairs each resolved field with the value from the
// historical hard-coded DefaultTheme.
//
//nolint:funlen // one entry per resolved value
func assertLegacyResolvedTheme(t *testing.T, theme *Theme, source string) {
	t.Helper()

	borderStyle := legacyForegroundStyle("#6272A4", false)
	frames := [][]byte{[]byte("⣾"), []byte("⣽"), []byte("⣻"), []byte("⢿"), []byte("⡿"), []byte("⣟"), []byte("⣯"), []byte("⣷")}

	fields := []struct {
		path     string
		got      any
		expected any
	}{
		{"Header.Title", theme.Header.Title.Style, legacyForegroundStyle("#00ADD8", true)},

		{"Status.OK", theme.Status.OK.Style, legacyForegroundStyle("#50FA7B", false)},
		{"Status.Warning", theme.Status.Warning.Style, legacyForegroundStyle("#FFB86C", false)},
		{"Status.Failed", theme.Status.Failed.Style, legacyForegroundStyle("#FF5555", false)},
		{"Status.Running", theme.Status.Running.Style, legacyForegroundStyle("#00BFFF", false)},
		{"Status.Icons.OK", theme.Status.Icons.OKBytes, legacyRuneBytes('✅')},
		{"Status.Icons.Failed", theme.Status.Icons.FailedBytes, legacyRuneBytes('🔴')},
		{"Status.Icons.Running", theme.Status.Icons.RunningBytes, legacyRuneBytes('🔄')},

		{"Table.Border", theme.Table.Border.Style, borderStyle},
		{"Table.Row", theme.Table.Row.Style, legacyForegroundStyle("#F8F8F2", false)},
		{"Table.SelectionHighlightBackground", theme.Table.SelectionHighlightBackground.Style, legacyBackgroundStyle("#3B3258")},
		{"Table.SelectionHighlightBorder", theme.Table.SelectionHighlightBorder.Style, legacyBackgroundStyle("#BD93F9")},

		{"PhaseStatus.Pill", theme.PhaseStatus.Pill.Style, style.NewStyle().Foreground(style.Color("#FFFFFF")).Bold(true).Padding(0, 1)},

		{"Chars.HeaderSeparator", theme.Chars.HeaderSeparatorBytes, []byte("│")},
		{"Chars.SnapshotIcon", theme.Chars.SnapshotIconBytes, legacyRuneBytes('◉')},
		{"Chars.ErrorIcon", theme.Chars.ErrorIconBytes, legacyRuneBytes('✗')},
		{"Chars.RowSpanMarker", theme.Chars.RowSpanMarkerBytes, legacyRuneBytes('󱞩')},
		{"Chars.HeaderTitleSep", theme.Chars.HeaderTitleSepBytes, []byte(":")},
		{"Chars.PhaseArrow", theme.Chars.PhaseArrowBytes, legacyRuneBytes('󰜴')},

		{"Border.Table", theme.Border.TableGlyphs, style.NormalBorder()},
		{"Border.Overlay", theme.Border.OverlayGlyphs, style.NormalBorder()},
		{"Border.Viewport", theme.Border.ViewportGlyphs, style.RoundedBorder()},
		{"Border.Notification", theme.Border.NotificationGlyphs, style.RoundedBorder()},

		{"Tree.Enumerator", theme.Tree.Enumerator.Style, borderStyle},
		{"Tree.Branch", theme.Tree.BranchBytes, []byte("├")},
		{"Tree.BranchLast", theme.Tree.BranchLastBytes, []byte("╰")},
		{"Tree.Vertical", theme.Tree.VerticalBytes, []byte("│")},
		{"Tree.Horizontal", theme.Tree.HorizontalBytes, []byte("─")},

		{"Footer.HelpKey", theme.Footer.HelpKey.Style, style.NewStyle().Foreground(style.Color("#FFFFFF"))},
		{"Footer.HelpDesc", theme.Footer.HelpDesc.Style, style.NewStyle().Foreground(style.Color("#8e8e8e"))},
		{"Footer.HelpSeparator", theme.Footer.HelpSeparator.Style, style.NewStyle().Foreground(style.Color("#6272A4"))},
		{"Footer.HelpSelectedKey", theme.Footer.HelpSelectedKey.Style, style.NewStyle().Foreground(style.Color("#8BE9FD")).Bold(true)},
		{"Footer.HelpSelectedDesc", theme.Footer.HelpSelectedDesc.Style, style.NewStyle().Foreground(style.Color("#568CAF"))},
		{"Footer.NotificationBaseStyle", theme.Footer.NotificationBaseStyle.Style, style.NewStyle().Bold(true)},

		{"Notification.DefaultFgColor", theme.Notification.DefaultFgColor, style.Color("#B4B4B4")},

		{"Flake.Style", theme.Flake.Style, legacyForegroundStyle("#F1FA8C", true)},
		{"Flake.Icon", theme.Flake.IconBytes, legacyRuneBytes('📁')},
		{"Installable.Style", theme.Installable.Style, legacyForegroundStyle("#FFB86C", false)},
		{"Installable.Icon", theme.Installable.IconBytes, legacyRuneBytes('📦')},
		{"OutputType.Style", theme.OutputType.Style, legacyForegroundStyle("#F8D97C", false)},
		{"OutputType.Icon", theme.OutputType.IconBytes, legacyRuneBytes('🧬')},
		{"Machine.Style", theme.Machine.Style, legacyForegroundStyle("#8BE9FD", false)},
		{"Machine.Icon", theme.Machine.IconBytes, legacyRuneBytes('💻')},
		{"Phase.Style", theme.Phase.Style, legacyForegroundStyle("#FF79C6", false)},
		{"Phase.Icon", theme.Phase.IconBytes, legacyRuneBytes('📋')},
		{"Command.Style", theme.Command.Style, legacyForegroundStyle("#BD93F9", false)},
		{"Command.Icon", theme.Command.IconBytes, legacyRuneBytes('⚙')},
		{"Error.Style", theme.Error.Style, legacyForegroundStyle("#FF5555", false)},
		{"Error.Icon", theme.Error.IconBytes, legacyRuneBytes('✗')},

		{"Spinner.Frames", theme.Spinner.FrameBytes, frames},
		{"Spinner.Interval", theme.Spinner.Interval.Duration(), time.Second / 10},
	}

	for _, field := range fields {
		assert.Equal(t, field.expected, field.got, "%s must derive the legacy golden: %s", source, field.path)
	}
}

func legacyForegroundStyle(color string, bold bool) style.Style {
	s := style.NewStyle().Foreground(style.Color(color))
	if bold {
		s = s.Bold(true)
	}

	return s
}

func legacyBackgroundStyle(color string) style.Style {
	return style.NewStyle().Background(style.Color(color))
}

func legacyRuneBytes(r rune) []byte {
	return []byte(string(r))
}
