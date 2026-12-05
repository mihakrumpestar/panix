package style

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const measuredHan = "\u6f22"

//nolint:paralleltest // mutates the process-global measured width overrides
func TestMeasuredRuneWidths(t *testing.T) {
	useStaticGlyphWidths(t)

	assert.Equal(t, 2, CellWidth([]byte(measuredHan)), "static table baseline")

	probe := map[string]int{"": 5, "a": 9, measuredHan: 1}
	InstallMeasuredGlyphWidths(probe)
	probe[measuredHan] = 4 // The installed snapshot must not retain the probe's map.

	assert.Equal(t, 1, CellWidth([]byte(measuredHan)))
	assert.Equal(t, 1, runeWidth('\u6f22'))
	assert.Equal(t, 5, CellWidth([]byte("hello")), "plain ASCII stays one cell per byte")
	assert.Equal(t, 1, CellWidth([]byte("a")), "the ASCII fast path ignores rune overrides")
	assert.Equal(t, 3, CellWidth([]byte("a"+measuredHan+"b")))
}

//nolint:paralleltest // mutates the process-global measured width overrides
func TestMeasuredSequenceWidths(t *testing.T) {
	useStaticGlyphWidths(t)

	const (
		gearVS16 = "\u2699\ufe0f"
		twoHan   = measuredHan + measuredHan
		threeHan = twoHan + measuredHan
	)

	tests := []struct {
		name  string
		glyph string
	}{
		{"VS16 sequence", gearVS16},
		{"ZWJ sequence", "\U0001F468\u200d\U0001F469"},
		{"ASCII-start keycap sequence", "1\ufe0f\u20e3"},
	}

	assert.Equal(t, 1, CellWidth([]byte(gearVS16)), "static table sums to one")

	probe := map[string]int{twoHan: 3, threeHan: 5}
	for _, tt := range tests {
		probe[tt.glyph] = 2
	}

	InstallMeasuredGlyphWidths(probe)

	assert.Equal(t, 5, CellWidth([]byte(threeHan)), "longest matching sequence wins")
	assert.Equal(t, 3, CellWidth([]byte(twoHan)))
	assert.Equal(t, 2, CellWidth([]byte(measuredHan)), "an unmatched rune keeps the static width")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, 2, CellWidth([]byte(tt.glyph)), "CellWidth must use the measured sequence")

			line := []byte(tt.glyph + "X")
			truncated := TruncateToWidth(line, 2, false)
			assert.Equal(t, tt.glyph, string(truncated), "truncation must not split the measured sequence")

			spliced := SpliceCells(line, 0, 2, []byte("Y"))
			assert.Equal(t, "Y X", string(spliced), "splicing must treat the sequence as two cells")

			wrapped := newTestLines(t)
			WrapBuf(wrapped, newTestLines(t, tt.glyph+" X"), 2, "")
			assertRows(t, wrapped, tt.glyph, "X")
		})
	}
}

//nolint:paralleltest // mutates the process-global measured width overrides
func TestClearMeasuredWidths(t *testing.T) {
	useStaticGlyphWidths(t)

	InstallMeasuredGlyphWidths(map[string]int{measuredHan: 3})

	probe := measuredGlyphWidths.Load()
	assert.NotNil(t, probe)

	for _, tt := range []struct {
		name  string
		clear func()
	}{
		{"nil map", func() { InstallMeasuredGlyphWidths(nil) }},
		{"empty map", func() { InstallMeasuredGlyphWidths(map[string]int{}) }},
		{"explicit reset", ResetMeasuredGlyphWidths},
	} {
		t.Run(tt.name, func(t *testing.T) {
			useStaticGlyphWidths(t)
			InstallMeasuredGlyphWidths(map[string]int{measuredHan: 1})
			assert.Equal(t, 1, CellWidth([]byte(measuredHan)))

			tt.clear()
			assert.Nil(t, measuredGlyphWidths.Load())
			assert.Equal(t, 2, CellWidth([]byte(measuredHan)))
		})

		assert.Same(t, probe, measuredGlyphWidths.Load(), "cleanup restores the previous probe snapshot")
	}
}

func useStaticGlyphWidths(t *testing.T) {
	t.Helper()

	previous := measuredGlyphWidths.Load()

	t.Cleanup(func() { measuredGlyphWidths.Store(previous) })
	ResetMeasuredGlyphWidths()
}
