package style

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCellWidth_StaticTablePins complements the shared rune and cell-width
// cases with more fallback classes and an unmeasured multi-rune sequence.
func TestCellWidth_StaticTablePins(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want int
	}{
		{"space", " ", 1},
		{"variation selector", "\ufe0f", 0},
		{"box drawing vertical", "│", 1},
		{"arrow", "→", 1},
		{"geometric shape", "▤", 1},
		{"shade block", "░", 1},
		{"warning sign", "⚠", 1},
		{"no entry", "⛔", 2},
		{"cjk ideograph", "\u6f22", 2},
		{"books", "📚", 2},
		{"ladder", "🪜", 2},
		{"log", "🪵", 2},
		{"nerd font private use", "\uf121", 1},
		// The fallback does not promote VS sequences; the live probe decides
		// what the terminal actually does.
		{"gear with variation selector", "⚙\ufe0f", 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, CellWidth([]byte(tc.in)), "CellWidth(%q)", tc.in)
		})
	}
}

func TestCellWidth_Equivalence(t *testing.T) {
	t.Parallel()

	tests := []string{
		"hello",
		"📋BUILD",
		"1 ",
		"",
		"📋 📦 💻 📋 ⚙ ✗",
		"nix build .#nixosConfigurations.machine",
		// Multi-line: should return max line width, not sum
		"line1\nline2longer\nline3",
		"╭──────╮\n│ text │\n╰──────╯\n",
		"short\nthis is a much longer line\nmid",
	}

	for _, tc := range tests {
		assert.Equal(t, lipgloss.Width(tc), CellWidth([]byte(tc)), "CellWidth(%q)", tc)
	}
}

func TestCellWidthANSI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input     string
		wantWidth int
	}{
		// Zone markers, including nested markers and markers around SGR.
		{"\x1b[1001zhello\x1b[1001z", 5},
		{"\x1b[1001zhello world\x1b[1001z", 11},
		{"\x1b[1001z\x1b[38;2;255;0;0mred\x1b[m\x1b[1001z", 3},
		{"prefix\x1b[1001zmiddle\x1b[1001zsuffix", 18},
		{"\x1b[1001z\x1b[1002zdouble\x1b[1002z\x1b[1001z", 6},

		// Cursor movement, private modes and erase commands.
		{"\x1b[1Ahello", 5},
		{"\x1b[2Chello", 5},
		{"\x1b[?25lhello", 5},
		{"\x1b[?25h\x1b[2Jhello", 5},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.wantWidth, CellWidth([]byte(tc.input)), "CellWidth(%q)", tc.input)
	}
}

func TestSkipANSI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  int
	}{
		{"\x1b[31m", 5},
		{"\x1b[1;32m", 7},
		{"\x1b[38;2;255;0;0m", 15},
		{"\x1b[?25l", 6},
		{"\x1b[31\nx", 4}, // stop before the malformed byte
		{"\x1b]title\x07x", 8},
		{"\x1b]title\x1b\\x", 9},
		{"\x1b]title", 7},
		{"\x1bPpayload\x1b\\", 2}, // width scanning does not consume DCS bodies
		{"a", 0},
		{"\x1b", 1},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.want, SkipANSI([]byte(tc.input), 0), "SkipANSI(%q)", tc.input)
	}
}

func TestStripANSI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  string
	}{
		{"", ""},
		{"\x1b[31m\x1b[0m", ""},
		{"\x1b[31mx\x1b[0m", "x"},
		{"\x1b[31mred\x1b[0m", "red"},
		{"\x1b[1mbold\x1b[0m", "bold"},
		{"\x1b[38;2;255;0;0mRGBcolor\x1b[0m", "RGBcolor"},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.want, string(StripANSI([]byte(tc.input))), "StripANSI(%q)", tc.input)
	}
}

func TestStripANSIOwnership(t *testing.T) {
	t.Parallel()

	const mixed = "mix\x1b[31m of\x1b[0m ansi"

	plain := []byte("no ansi")
	styled := []byte(mixed)
	borrowed := StripANSI(plain)
	stripped := StripANSI(styled)

	require.Equal(t, "no ansi", string(borrowed))
	require.Equal(t, "mix of ansi", string(stripped))
	assert.Same(t, &plain[0], &borrowed[0])
	assert.NotSame(t, &styled[0], &stripped[0])
	assert.Equal(t, mixed, string(styled))
}
