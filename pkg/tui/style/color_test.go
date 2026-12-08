package style

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestColorRGBA(t *testing.T) {
	t.Parallel()

	type rgba [4]uint32

	tests := []struct {
		color Color
		want  rgba
	}{
		// Truecolor and the legacy RGBA behavior for invalid hex digits.
		{"#000000", rgba{0, 0, 0, 0xFFFF}},
		{"#FF0000", rgba{0xFFFF, 0, 0, 0xFFFF}},
		{"#00FF00", rgba{0, 0xFFFF, 0, 0xFFFF}},
		{"#0000FF", rgba{0, 0, 0xFFFF, 0xFFFF}},
		{"#F1FA8C", rgba{0xF1F1, 0xFAFA, 0x8C8C, 0xFFFF}},
		{"#50FA7B", rgba{0x5050, 0xFAFA, 0x7B7B, 0xFFFF}},
		{"#ZZZZZZ", rgba{0, 0, 0, 0xFFFF}},

		// The ANSI palette, followed by representatives of the RGB cube and grayscale ramp.
		{"0", rgba{0, 0, 0, 0xFFFF}},                 // black
		{"1", rgba{0x8080, 0, 0, 0xFFFF}},            // red
		{"2", rgba{0, 0x8080, 0, 0xFFFF}},            // green
		{"3", rgba{0x8080, 0x8080, 0, 0xFFFF}},       // yellow
		{"4", rgba{0, 0, 0x8080, 0xFFFF}},            // blue
		{"5", rgba{0x8080, 0, 0x8080, 0xFFFF}},       // magenta
		{"6", rgba{0, 0x8080, 0x8080, 0xFFFF}},       // cyan
		{"7", rgba{0xC0C0, 0xC0C0, 0xC0C0, 0xFFFF}},  // white
		{"8", rgba{0x8080, 0x8080, 0x8080, 0xFFFF}},  // bright black
		{"9", rgba{0xFFFF, 0, 0, 0xFFFF}},            // bright red
		{"10", rgba{0, 0xFFFF, 0, 0xFFFF}},           // bright green
		{"11", rgba{0xFFFF, 0xFFFF, 0, 0xFFFF}},      // bright yellow
		{"12", rgba{0, 0, 0xFFFF, 0xFFFF}},           // bright blue
		{"13", rgba{0xFFFF, 0, 0xFFFF, 0xFFFF}},      // bright magenta
		{"14", rgba{0, 0xFFFF, 0xFFFF, 0xFFFF}},      // bright cyan
		{"15", rgba{0xFFFF, 0xFFFF, 0xFFFF, 0xFFFF}}, // bright white
		{"16", rgba{0, 0, 0, 0xFFFF}},
		{"196", rgba{0xFFFF, 0, 0, 0xFFFF}},
		{"232", rgba{0x0808, 0x0808, 0x0808, 0xFFFF}},
		{"255", rgba{0xEEEE, 0xEEEE, 0xEEEE, 0xFFFF}},

		// Unset, malformed or out-of-range values are transparent.
		{"", rgba{}},
		{"#FF", rgba{}},
		{"#FF0000FF", rgba{}},
		{"FF0000", rgba{}},
		{"-1", rgba{}},
		{"256", rgba{}},
		{"abc", rgba{}},
	}

	for _, tt := range tests {
		red, green, blue, alpha := tt.color.RGBA()
		got := rgba{red, green, blue, alpha}
		assert.Equal(t, tt.want, got, "RGBA(%q)", tt.color)
	}
}

func TestColorPrefixes(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		color Color
		fg    string
		bg    string
	}{
		{"", "", ""},
		{"#XYZ", "", ""},
		{"#FF8000", "\x1b[38;2;255;128;0m", "\x1b[48;2;255;128;0m"},
		{"#64C832", "\x1b[38;2;100;200;50m", "\x1b[48;2;100;200;50m"},
		{"196", "\x1b[38;2;255;0;0m", "\x1b[48;2;255;0;0m"},
	} {
		assert.Equal(t, tt.fg, string(colorToFgPrefix(tt.color)), "foreground for %q", tt.color)
		assert.Equal(t, tt.bg, string(colorToBgPrefix(tt.color)), "background for %q", tt.color)
	}
}

func TestHexVal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		want  uint8
	}{
		{"00", 0},
		{"FF", 255},
		{"ff", 255},
		{"0A", 10},
		{"a0", 160},
		{"1F", 31},
		{"AB", 171},
	}

	for _, tc := range cases {
		assert.Equal(t, tc.want, hexVal(tc.input))
	}
}

// TestParseColor is the grammar table for the shared color parser:
// strict "#RRGGBB" hex or a decimal 0-255 palette index.
func TestParseColor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "lowercase hex", value: "#31748f", valid: true},
		{name: "uppercase hex", value: "#AABBCC", valid: true},
		{name: "palette index zero", value: "0", valid: true},
		{name: "palette index max", value: "255", valid: true},
		{name: "palette index middle", value: "139", valid: true},
		{name: "empty is unset", value: ""},
		{name: "non-hex digits", value: "#zzzzzz"},
		{name: "short hex", value: "#fff"},
		{name: "long hex", value: "#31748f00"},
		{name: "hex without hash", value: "31748f"},
		{name: "index out of range", value: "300"},
		{name: "negative index", value: "-1"},
		{name: "not a color", value: "not-a-color"},
		{name: "hex with whitespace", value: " #fff000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			color, err := ParseColor(tt.value)

			if tt.valid {
				require.NoError(t, err)
				assert.Equal(t, tt.value, string(color))
			} else {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "invalid color")
			}
		})
	}
}
