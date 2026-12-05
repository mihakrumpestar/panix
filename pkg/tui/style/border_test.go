package style

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBorderPresets pins the full glyph and unset color fields of every preset.
//
//nolint:funlen // large preset glyph table
func TestBorderPresets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                 string
		top, middle, bottom  [3]string
		horizontal, vertical string
		constructor          func() Border
	}{
		{
			name:        "sharp",
			top:         [3]string{"┌", "┬", "┐"},
			middle:      [3]string{"├", "┼", "┤"},
			bottom:      [3]string{"└", "┴", "┘"},
			horizontal:  "─",
			vertical:    "│",
			constructor: NormalBorder,
		},
		{
			name:        "rounded",
			top:         [3]string{"╭", "┬", "╮"},
			middle:      [3]string{"├", "┼", "┤"},
			bottom:      [3]string{"╰", "┴", "╯"},
			horizontal:  "─",
			vertical:    "│",
			constructor: RoundedBorder,
		},
		{
			name:       "double",
			top:        [3]string{"╔", "╦", "╗"},
			middle:     [3]string{"╠", "╬", "╣"},
			bottom:     [3]string{"╚", "╩", "╝"},
			horizontal: "═",
			vertical:   "║",
		},
		{
			name:       "heavy",
			top:        [3]string{"┏", "┳", "┓"},
			middle:     [3]string{"┣", "╋", "┫"},
			bottom:     [3]string{"┗", "┻", "┛"},
			horizontal: "━",
			vertical:   "┃",
		},
		{
			name:       "ascii",
			top:        [3]string{"+", "+", "+"},
			middle:     [3]string{"+", "+", "+"},
			bottom:     [3]string{"+", "+", "+"},
			horizontal: "-",
			vertical:   "|",
		},
		{
			name:       "dashed",
			top:        [3]string{"┌", "┬", "┐"},
			middle:     [3]string{"├", "┼", "┤"},
			bottom:     [3]string{"└", "┴", "┘"},
			horizontal: "╌",
			vertical:   "┊",
		},
		{
			name:       "blank",
			top:        [3]string{" ", " ", " "},
			middle:     [3]string{" ", " ", " "},
			bottom:     [3]string{" ", " ", " "},
			horizontal: " ",
			vertical:   " ",
		},
		{
			name:        "markdown",
			top:         [3]string{"|", "|", "|"},
			middle:      [3]string{"|", "|", "|"},
			bottom:      [3]string{"|", "|", "|"},
			horizontal:  "-",
			vertical:    "|",
			constructor: MarkdownBorder,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := BorderByName(tt.name)
			require.True(t, ok, "preset %q must be known", tt.name)

			expected := Border{
				TopLeft:     []byte(tt.top[0]),
				TopMid:      []byte(tt.top[1]),
				TopRight:    []byte(tt.top[2]),
				LeftMid:     []byte(tt.middle[0]),
				MidMid:      []byte(tt.middle[1]),
				RightMid:    []byte(tt.middle[2]),
				BottomLeft:  []byte(tt.bottom[0]),
				BottomMid:   []byte(tt.bottom[1]),
				BottomRight: []byte(tt.bottom[2]),
				Horizontal:  []byte(tt.horizontal),
				Vertical:    []byte(tt.vertical),
			}
			assert.Equal(t, expected, got)

			if tt.constructor != nil {
				assert.Equal(t, expected, tt.constructor(), "named constructor")
			}
		})
	}

	assert.Equal(t, Border{}, HiddenBorder(), "hidden stays a zero value, not a preset")
}

// TestBorderByName_Unknown proves unknown names never resolve to glyphs:
// callers fall back to a default preset instead of guessing.
func TestBorderByName_Unknown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		lookup string
	}{
		{name: "empty name", lookup: ""},
		{name: "unknown name", lookup: "no-such-border"},
		{name: "case sensitive", lookup: "SHARP"},
		{name: "hidden is not a preset", lookup: "hidden"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := BorderByName(tt.lookup)

			assert.False(t, ok)
			assert.Equal(t, Border{}, got)
		})
	}
}

// TestBorderNames proves BorderNames is the sorted registry key set.
func TestBorderNames(t *testing.T) {
	t.Parallel()

	expected := []string{"ascii", "blank", "dashed", "double", "heavy", "markdown", "rounded", "sharp"}

	assert.Equal(t, expected, BorderNames())
}

// TestBorderPresets_SingleCellGlyphs guards the invariant every border layout
// site relies on: each registry glyph occupies exactly one terminal cell, so
// border math can count glyphs and cells interchangeably.
func TestBorderPresets_SingleCellGlyphs(t *testing.T) {
	t.Parallel()

	for _, name := range BorderNames() {
		brd, ok := BorderByName(name)
		require.True(t, ok, "preset %q must resolve", name)

		glyphs := map[string][]byte{
			"TopLeft":     brd.TopLeft,
			"TopRight":    brd.TopRight,
			"BottomLeft":  brd.BottomLeft,
			"BottomRight": brd.BottomRight,
			"Horizontal":  brd.Horizontal,
			"Vertical":    brd.Vertical,
			"TopMid":      brd.TopMid,
			"BottomMid":   brd.BottomMid,
			"LeftMid":     brd.LeftMid,
			"RightMid":    brd.RightMid,
			"MidMid":      brd.MidMid,
		}

		for field, glyph := range glyphs {
			assert.Equal(t, 1, CellWidth(glyph),
				"preset %q field %s glyph %q must be exactly one cell", name, field, glyph)
		}
	}
}
