package theme

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rosePineBaseDawn is the canonical rose-pine-dawn base hex
// (rose-pine/neovim palette.lua), used by the readability check.
const rosePineBaseDawn = "#faf4ed"

// rosePineRoles pairs the curated UI roles with their JSON paths and canonical
// hexes. Gradient pairs are pinned separately.
var rosePineRoles = []struct {
	name         string
	hue          string
	field        string
	rosePine     string
	rosePineDawn string
}{
	{"header title", "iris", "header.title.fg", "#c4a7e7", "#907aa9"},
	{"status ok", "pine", "status.ok.fg", "#31748f", "#286983"},
	{"status warning", "gold", "status.warning.fg", "#f6c177", "#ea9d34"},
	{"status failed", "love", "status.failed.fg", "#eb6f92", "#b4637a"},
	{"status running", "foam", "status.running.fg", "#9ccfd8", "#56949f"},
	{"table border", "muted", "table.border.fg", "#6e6a86", "#9893a5"},
	{"table row", "text", "table.row.fg", "#e0def4", "#464261"},
	{"selection background", "highlight_med", "table.selection_highlight_background.bg", "#403d52", "#dfdad9"},
	{"selection border", "iris", "table.selection_highlight_border.bg", "#c4a7e7", "#907aa9"},
	{"pill label", "text", "phase_status.pill.fg", "#e0def4", "#464261"},
	{"tree enumerator", "muted", "tree.enumerator.fg", "#6e6a86", "#9893a5"},
	{"footer help key", "text", "footer.help_key.fg", "#e0def4", "#464261"},
	{"footer help desc", "muted", "footer.help_desc.fg", "#6e6a86", "#9893a5"},
	{"footer help separator", "muted", "footer.help_separator.fg", "#6e6a86", "#9893a5"},
	{"footer help selected key", "iris", "footer.help_selected_key.fg", "#c4a7e7", "#907aa9"},
	{"footer help selected desc", "pine", "footer.help_selected_desc.fg", "#31748f", "#286983"},
	{"notification", "subtle", "notification.default_fg_color", "#908caa", "#797593"},
	{"flake", "gold", "flake.color", "#f6c177", "#ea9d34"},
	{"installable", "gold", "installable.color", "#f6c177", "#ea9d34"},
	{"output type", "gold", "output_type.color", "#f6c177", "#ea9d34"},
	{"machine", "foam", "machine.color", "#9ccfd8", "#56949f"},
	{"phase", "rose", "phase.color", "#ebbcba", "#d7827e"},
	{"command", "iris", "command.color", "#c4a7e7", "#907aa9"},
	{"error", "love", "error.color", "#eb6f92", "#b4637a"},
}

// TestBuiltinThemesRosePineRoleMapping pins the canonical Rosé Pine hexes on the
// right theme roles, read from the embedded themes: hexes must never be invented
// or altered.
func TestBuiltinThemesRosePineRoleMapping(t *testing.T) {
	t.Parallel()

	themes := mustEmbeddedThemes()
	require.Contains(t, themes, "rose-pine")
	require.Contains(t, themes, "rose-pine-dawn")

	rosePine := themeColorFields(themes["rose-pine"])
	dawn := themeColorFields(themes["rose-pine-dawn"])

	for _, role := range rosePineRoles {
		t.Run(role.name+" is "+role.hue, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, role.rosePine, rosePine[role.field])
			assert.Equal(t, role.rosePineDawn, dawn[role.field])
		})
	}
}

// TestBuiltinThemesRosePineGradientPairs asserts the gradient pairs use the
// documented adjacent-hue pairs.
func TestBuiltinThemesRosePineGradientPairs(t *testing.T) {
	t.Parallel()

	themes := mustEmbeddedThemes()

	tests := []struct {
		name         string
		pair         func(Theme) ThemePair
		rosePine     ThemePair
		rosePineDawn ThemePair
	}{
		{
			name:         "running is iris+foam",
			pair:         func(th Theme) ThemePair { return th.PhaseStatus.Running },
			rosePine:     ThemePair{"#c4a7e7", "#9ccfd8"},
			rosePineDawn: ThemePair{"#907aa9", "#56949f"},
		},
		{
			name:         "failed is love+rose",
			pair:         func(th Theme) ThemePair { return th.PhaseStatus.Failed },
			rosePine:     ThemePair{"#eb6f92", "#ebbcba"},
			rosePineDawn: ThemePair{"#b4637a", "#d7827e"},
		},
		{
			name:         "done is pine+foam",
			pair:         func(th Theme) ThemePair { return th.PhaseStatus.Done },
			rosePine:     ThemePair{"#31748f", "#9ccfd8"},
			rosePineDawn: ThemePair{"#286983", "#56949f"},
		},
		{
			name:         "default is muted+subtle",
			pair:         func(th Theme) ThemePair { return th.PhaseStatus.Default },
			rosePine:     ThemePair{"#6e6a86", "#908caa"},
			rosePineDawn: ThemePair{"#9893a5", "#797593"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.rosePine, tt.pair(themes["rose-pine"]))
			assert.Equal(t, tt.rosePineDawn, tt.pair(themes["rose-pine-dawn"]))
		})
	}
}

// TestBuiltinThemesRosePineStyle pins the full curated style of the Rosé Pine
// themes. Bold flags are explicit: roles omitted from the curated bold list stay
// non-bold even where the default theme is bold (the flake entity).
func TestBuiltinThemesRosePineStyle(t *testing.T) {
	t.Parallel()

	themes := mustEmbeddedThemes()
	rosePine, ok := themes["rose-pine"]
	require.True(t, ok)

	assert.Equal(t, ThemeBorder{Table: "rounded", Overlay: "rounded", Viewport: "rounded", Notification: "rounded"}, clearDerived(rosePine.Border))
	assert.Equal(t, ThemeChars{
		HeaderSeparator: "│", SnapshotIcon: "❖", ErrorIcon: "✕",
		RowSpanMarker: "↪", HeaderTitleSep: "•", PhaseArrow: "➜",
	}, clearDerived(rosePine.Chars))
	assert.Equal(t, ThemeStatusIcons{OK: "✓", Failed: "✗", Running: "🔄"}, clearDerived(rosePine.Status.Icons))
	assert.Equal(t, [7]string{"❄", "📦", "🧬", "🖥", "📋", "⚙", "⚠"}, entityIcons(rosePine))
	assert.Equal(t, new(true), rosePine.PhaseStatus.Pill.Bold)
	assert.Equal(t, new(1), rosePine.PhaseStatus.Pill.PadX)
	assert.Equal(t, new(true), rosePine.Footer.HelpSelectedKey.Bold)
	assert.Equal(t, new(false), rosePine.Flake.Bold, "the flake bold flag must be explicitly false")
	assert.Equal(t, new(false), rosePine.Header.Title.Bold, "the header title bold flag must be explicitly false")
	assert.Equal(t, []string{"◇", "◈", "◆", "◈"}, rosePine.Spinner.Frames)
	assert.Equal(t, 150*time.Millisecond, rosePine.Spinner.Interval.Duration())

	dawn, ok := themes["rose-pine-dawn"]
	require.True(t, ok)

	assert.Equal(t, ThemeBorder{Table: "blank", Overlay: "rounded", Viewport: "blank", Notification: "rounded"}, clearDerived(dawn.Border))
	assert.Equal(t, ThemeChars{
		HeaderSeparator: "•", SnapshotIcon: "✿", ErrorIcon: "✗",
		RowSpanMarker: "↪", HeaderTitleSep: "·", PhaseArrow: "▶",
	}, clearDerived(dawn.Chars))
	assert.Equal(t, ThemeStatusIcons{OK: "✅", Failed: "✖", Running: "⏳"}, clearDerived(dawn.Status.Icons))
	assert.Equal(t, [7]string{"📁", "📦", "🗂", "🖥", "🪜", "⚙", "⚠"}, entityIcons(dawn))
	assert.Equal(t, new(true), dawn.PhaseStatus.Pill.Bold)
	assert.Equal(t, new(2), dawn.PhaseStatus.Pill.PadX)
	assert.Equal(t, new(false), dawn.Flake.Bold, "the flake bold flag must be explicitly false")
	assert.Equal(t, new(false), dawn.Header.Title.Bold, "the header title bold flag must be explicitly false")
	assert.Equal(t, new(false), dawn.Footer.HelpSelectedKey.Bold, "the footer help selected key bold flag must be explicitly false")
	assert.Equal(t, []string{"°", "☼", "☀", "☼"}, dawn.Spinner.Frames)
	assert.Equal(t, 170*time.Millisecond, dawn.Spinner.Interval.Duration())
}

// entityIcons returns the log entity icons in a fixed order (flake, installable,
// output type, machine, phase, command, error).
func entityIcons(theme Theme) [7]string {
	return [7]string{
		theme.Flake.Icon,
		theme.Installable.Icon,
		theme.OutputType.Icon,
		theme.Machine.Icon,
		theme.Phase.Icon,
		theme.Command.Icon,
		theme.Error.Icon,
	}
}

// TestRosePineDawnForegroundsReadableOnLightBase asserts every foreground role of
// the merged rose-pine-dawn theme uses the dark palette: each must be darker than
// the light base background.
func TestRosePineDawnForegroundsReadableOnLightBase(t *testing.T) {
	t.Parallel()

	dawn := defaultTheme().Merge(mustEmbeddedThemes()["rose-pine-dawn"])

	baseLuminance, err := relativeLuminance(rosePineBaseDawn)
	require.NoError(t, err)

	fields := themeColorFields(dawn)

	for _, role := range rosePineRoles {
		if strings.HasSuffix(role.field, ".bg") {
			continue
		}

		t.Run(role.name, func(t *testing.T) {
			t.Parallel()

			foreground := fields[role.field]
			foregroundLuminance, parseErr := relativeLuminance(foreground)
			require.NoError(t, parseErr)

			assert.Less(t, foregroundLuminance, baseLuminance,
				"foreground %s (%s) must be darker than the light base %s", role.name, foreground, rosePineBaseDawn)
		})
	}
}

// TestBuiltinThemesRenderCanonicalColors asserts the merged themes render the
// canonical colors into the runtime styles, end to end through derivation.
func TestBuiltinThemesRenderCanonicalColors(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()

	tests := []struct {
		name     string
		theme    string
		okColor  string
		rowColor string
	}{
		{name: "rose-pine renders pine and text", theme: "rose-pine", okColor: "#31748f", rowColor: "#e0def4"},
		{name: "rose-pine-dawn renders pine and text", theme: "rose-pine-dawn", okColor: "#286983", rowColor: "#464261"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scheme, ok := reg.Build(tt.theme)
			require.True(t, ok)

			assert.Equal(t, style.Color(tt.okColor), scheme.Status.OK.Style.GetForeground())
			assert.Equal(t, style.Color(tt.rowColor), scheme.Table.Row.Style.GetForeground())
		})
	}
}

// relativeLuminance computes the WCAG relative luminance of a hex color.
func relativeLuminance(hex string) (float64, error) {
	parsed, err := style.ParseColor(hex)
	if err != nil {
		return 0, errors.Wrapf(err, "parse color %q", hex)
	}

	red, green, blue := style.ColorToRGB8(parsed)

	lin := func(channel uint8) float64 {
		value := float64(channel) / 255.0 //nolint:mnd // 8-bit channel scaling
		if value <= 0.03928 {             //nolint:mnd // WCAG threshold
			return value / 12.92 //nolint:mnd // WCAG slope
		}

		return math.Pow((value+0.055)/1.055, 2.4) //nolint:mnd // WCAG gamma
	}

	return 0.2126*lin(red) + 0.7152*lin(green) + 0.0722*lin(blue), nil //nolint:mnd // WCAG coefficients
}
