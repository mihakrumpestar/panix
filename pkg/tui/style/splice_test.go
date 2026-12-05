package style

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// wideRune is a double width rune fixture for straddle cases.
const wideRune = "\u6f22" //nolint:gosmopolitan // double width rune test fixture

// spliceCase pins both the exact output bytes and the composed row width.
type spliceCase struct {
	name        string
	line        string
	start       int
	end         int
	replacement string
	want        string
	wantWidth   int
}

func runSpliceCases(t *testing.T, cases []spliceCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := SpliceCells([]byte(tt.line), tt.start, tt.end, []byte(tt.replacement))

			assert.Equal(t, tt.want, string(got))
			assert.Equal(t, tt.wantWidth, CellWidth(got), "composed row width")
		})
	}
}

func TestSpliceCells(t *testing.T) {
	t.Parallel()

	runSpliceCases(t, []spliceCase{
		{
			name: "plain splice keeps both sides",
			line: "abcdef", start: 2, end: 4, replacement: "XY",
			want:      "abXYef",
			wantWidth: 6,
		},
		{
			name: "short replacement is space padded to the range",
			line: "abcdef", start: 2, end: 5, replacement: "XY",
			want:      "abXY f",
			wantWidth: 6,
		},
		{
			name: "long replacement is truncated to the range",
			line: "abcdef", start: 2, end: 3, replacement: "XYZ",
			want:      "abXdef",
			wantWidth: 6,
		},
		{
			name: "row shorter than start is blank padded up to it",
			line: "ab", start: 4, end: 6, replacement: "XY",
			want:      "ab  XY",
			wantWidth: 6,
		},
		{
			name: "row shorter than end covers no tail cells",
			line: "abcdef", start: 2, end: 10, replacement: "XY",
			want:      "abXY      ",
			wantWidth: 10,
		},
		{
			name: "row shorter than the whole range aligns both sides",
			line: "ab", start: 4, end: 8, replacement: "X",
			want:      "ab  X   ",
			wantWidth: 8,
		},
		{
			name: "empty range inserts without dropping cells",
			line: "abcdef", start: 3, end: 3, replacement: "X",
			want:      "abcXdef",
			wantWidth: 7,
		},
		{
			name: "clamped range splices from the row start",
			line: "abcdef", start: -2, end: 1, replacement: "X",
			want:      "Xbcdef",
			wantWidth: 6,
		},
	})
}

func TestSpliceCellsWideRunes(t *testing.T) {
	t.Parallel()

	const line = "a" + wideRune + "b"

	runSpliceCases(t, []spliceCase{
		{
			name: "wide rune split at start fills its head cells with blanks",
			line: line, start: 2, end: 3, replacement: "X",
			want:      "a Xb",
			wantWidth: 4,
		},
		{
			name: "wide rune split at end fills its tail cells with blanks",
			line: line, start: 1, end: 2, replacement: "X",
			want:      "aX b",
			wantWidth: 4,
		},
	})
}

func TestSpliceCellsStyled(t *testing.T) {
	t.Parallel()

	runSpliceCases(t, []spliceCase{
		{
			name: "styled sides keep their style state",
			line: "\x1b[31mabcdef\x1b[m", start: 2, end: 4, replacement: "XY",
			want:      "\x1b[31mab\x1b[mXY\x1b[m\x1b[31mef\x1b[m",
			wantWidth: 6,
		},
		{
			name: "tail style set before the cut is restored after the splice",
			line: "\x1b[31mabc\x1b[mdef", start: 1, end: 2, replacement: "X",
			want:      "\x1b[31ma\x1b[mX\x1b[m\x1b[31mc\x1b[mdef",
			wantWidth: 6,
		},
		{
			name: "style change between head and tail is replayed",
			line: "ab\x1b[31mcd", start: 2, end: 2, replacement: "X",
			want:      "ab\x1b[31m\x1b[mX\x1b[m\x1b[31mcd",
			wantWidth: 5,
		},
		{
			name: "replacement keeps its own styles",
			line: "abcdef", start: 2, end: 4, replacement: "\x1b[32mXY\x1b[m",
			want:      "ab\x1b[32mXY\x1b[m\x1b[mef",
			wantWidth: 6,
		},
		{
			name: "end style state of the line survives a full replacement",
			line: "\x1b[31mab", start: 0, end: 2, replacement: "X",
			want:      "\x1b[31m\x1b[mX \x1b[m\x1b[31m",
			wantWidth: 2,
		},
	})
}

// TestSpliceCellsIdempotent pins the compositing invariant of overlays:
// splicing the same replacement into the same range twice yields identical
// bytes on plain rows.
func TestSpliceCellsIdempotent(t *testing.T) {
	t.Parallel()

	line := []byte("0123456789")

	once := SpliceCells(line, 3, 5, []byte("XY"))
	twice := SpliceCells(once, 3, 5, []byte("XY"))

	assert.Equal(t, "012XY56789", string(once))
	assert.Equal(t, string(once), string(twice))
}
