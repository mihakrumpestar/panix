package overlay

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

// composeCase describes one composition expectation. A nil region composes
// over the whole frame with Compose, otherwise over the region with
// ComposeRegion.
type composeCase struct {
	name      string
	frameRows []string
	region    *Rect
	boxLines  []string
	want      []string
	wantPlace Placement
}

func testFrame(rows ...string) *buffer.LinesBufDiff {
	frame := buffer.NewLinesBufDiff()
	frame.WriteLines(toBytes(rows))

	return frame
}

func testBox(lines ...string) *Box {
	return NewBox(toBytes(lines), WithStyle(style.NewStyle()))
}

// withReplacedRows keeps every background row except the explicit expected rows.
func withReplacedRows(rows []string, start int, replacements ...string) []string {
	want := append([]string(nil), rows...)
	copy(want[start:start+len(replacements)], replacements)

	return want
}

type rowReader interface {
	Len() int
	Line(i int) []byte
}

func rowStrings(rows rowReader) []string {
	out := make([]string, rows.Len())

	for i := range out {
		out[i] = string(rows.Line(i))
	}

	return out
}

func runComposeCases(t *testing.T, cases []composeCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			frame := testFrame(tt.frameRows...)
			box := testBox(tt.boxLines...)

			var place Placement

			if tt.region == nil {
				place = Compose(frame, box)
			} else {
				place = ComposeRegion(frame, box, *tt.region)
			}

			assert.Equal(t, tt.wantPlace, place, "placement")
			assert.Equal(t, tt.want, rowStrings(frame), "frame rows")
		})
	}
}

func TestCompose(t *testing.T) {
	t.Parallel()

	evenFrame := slices.Repeat([]string{"ffffffffff"}, 8)
	oddFrame := slices.Repeat([]string{"fffffffff"}, 7)

	runComposeCases(t, []composeCase{
		{
			name:      "centering even frame even box",
			frameRows: evenFrame,
			boxLines:  []string{"bbbbbb", "bbbbbb", "bbbbbb", "bbbbbb"},
			want:      withReplacedRows(evenFrame, 2, "ffbbbbbbff", "ffbbbbbbff", "ffbbbbbbff", "ffbbbbbbff"),
			wantPlace: Placement{Row: 2, Col: 2, Height: 4, Width: 6},
		},
		{
			name:      "centering odd frame odd box",
			frameRows: oddFrame,
			boxLines:  []string{"bbbbb", "bbbbb", "bbbbb"},
			want:      withReplacedRows(oddFrame, 2, "ffbbbbbff", "ffbbbbbff", "ffbbbbbff"),
			wantPlace: Placement{Row: 2, Col: 2, Height: 3, Width: 5},
		},
		{
			name:      "centering even frame odd box floor bias",
			frameRows: evenFrame,
			boxLines:  []string{"bbbbb", "bbbbb", "bbbbb"},
			want:      withReplacedRows(evenFrame, 2, "ffbbbbbfff", "ffbbbbbfff", "ffbbbbbfff"),
			wantPlace: Placement{Row: 2, Col: 2, Height: 3, Width: 5},
		},
		{
			name:      "centering odd frame even box floor bias",
			frameRows: oddFrame,
			boxLines:  []string{"bbbb", "bbbb"},
			want:      withReplacedRows(oddFrame, 2, "ffbbbbfff", "ffbbbbfff"),
			wantPlace: Placement{Row: 2, Col: 2, Height: 2, Width: 4},
		},
	})
}

func TestComposeClamping(t *testing.T) {
	t.Parallel()

	twoRows := []string{"ffff", "ffff"}
	runComposeCases(t, []composeCase{
		{
			name:      "box taller than frame is clipped",
			frameRows: twoRows,
			boxLines:  []string{"bbbb", "cccc", "dddd"},
			want:      []string{"bbbb", "cccc"},
			wantPlace: Placement{Row: 0, Col: 0, Height: 2, Width: 4},
		},
		{
			name:      "box wider than frame is clipped",
			frameRows: []string{"fff", "fff", "fff"},
			boxLines:  []string{"bbbbb"},
			want:      []string{"fff", "bbb", "fff"},
			wantPlace: Placement{Row: 1, Col: 0, Height: 1, Width: 3},
		},
		{
			name:      "box filling the frame exactly",
			frameRows: twoRows,
			boxLines:  []string{"bbbb", "bbbb"},
			want:      []string{"bbbb", "bbbb"},
			wantPlace: Placement{Row: 0, Col: 0, Height: 2, Width: 4},
		},
	})
}

func TestComposeKeepsSurroundingFrame(t *testing.T) {
	t.Parallel()

	redRows := slices.Repeat([]string{"\x1b[31mffffffff\x1b[m"}, 3)
	runComposeCases(t, []composeCase{
		{
			name:      "no bleed into rows above or below the box",
			frameRows: []string{"row0", "row1", "row2", "row3", "row4", "row5"},
			boxLines:  []string{"bb", "cc"},
			want:      []string{"row0", "row1", "rbb2", "rcc3", "row4", "row5"},
			wantPlace: Placement{Row: 2, Col: 1, Height: 2, Width: 2},
		},
		{
			name:      "preserves content on both sides of the box",
			frameRows: []string{"0123456789abcdef"},
			boxLines:  []string{"xyz"},
			want:      []string{"012345xyz9abcdef"},
			wantPlace: Placement{Row: 0, Col: 6, Height: 1, Width: 3},
		},
		{
			name:      "styled frame keeps its style around the box",
			frameRows: redRows,
			boxLines:  []string{"bb"},
			want:      withReplacedRows(redRows, 1, "\x1b[31mfff\x1b[m"+"bb"+"\x1b[m\x1b[31mfff\x1b[m"),
			wantPlace: Placement{Row: 1, Col: 3, Height: 1, Width: 2},
		},
	})
}

func TestComposeTwoBoxes(t *testing.T) {
	t.Parallel()

	rows := slices.Repeat([]string{"ffffffff"}, 8)
	frame := testFrame(rows...)
	placeA := Compose(frame, testBox("aaaaaa", "aaaaaa", "aaaaaa", "aaaaaa"))
	placeB := Compose(frame, testBox("bbbb", "bbbb"))

	assert.Equal(t, Placement{Row: 2, Col: 1, Height: 4, Width: 6}, placeA)
	assert.Equal(t, Placement{Row: 3, Col: 2, Height: 2, Width: 4}, placeB)

	want := withReplacedRows(rows, 2, "faaaaaaf", "fabbbbaf", "fabbbbaf", "faaaaaaf")
	assert.Equal(t, want, rowStrings(frame), "second box splices over the first within its own rows")
}

func TestComposeIdempotent(t *testing.T) {
	t.Parallel()

	rows := slices.Repeat([]string{"ffff"}, 6)
	frame := testFrame(rows...)
	box := testBox("bb", "cc")

	first := Compose(frame, box)
	afterFirst := rowStrings(frame)

	second := Compose(frame, box)

	assert.Equal(t, first, second, "placement must be stable")
	assert.Equal(t, afterFirst, rowStrings(frame), "composing the same box twice must not change the frame")

	fresh := testFrame(rows...)
	Compose(fresh, box)

	assert.Equal(t, afterFirst, rowStrings(fresh), "composition must be deterministic")
}

func TestComposeRegion(t *testing.T) {
	t.Parallel()

	rows := slices.Repeat([]string{"ffffffffffff"}, 6)
	runComposeCases(t, []composeCase{
		{
			name:      "centered within region",
			frameRows: rows,
			region:    &Rect{Row: 1, Col: 2, Height: 4, Width: 8},
			boxLines:  []string{"bbbb", "bbbb", "bbbb"},
			want:      withReplacedRows(rows, 1, "ffffbbbbffff", "ffffbbbbffff", "ffffbbbbffff"),
			wantPlace: Placement{Row: 1, Col: 4, Height: 3, Width: 4},
		},
		{
			name:      "region clamped to frame bottom",
			frameRows: rows,
			region:    &Rect{Row: 5, Col: 0, Height: 4, Width: 12},
			boxLines:  []string{"bbbb"},
			want:      withReplacedRows(rows, 5, "ffffbbbbffff"),
			wantPlace: Placement{Row: 5, Col: 4, Height: 1, Width: 4},
		},
		{
			name:      "negative region origin is clamped",
			frameRows: rows,
			region:    &Rect{Row: -3, Col: -2, Height: 5, Width: 10},
			boxLines:  []string{"bb"},
			want:      withReplacedRows(rows, 2, "ffffbbffffff"),
			wantPlace: Placement{Row: 2, Col: 4, Height: 1, Width: 2},
		},
		{
			name:      "box larger than region is clipped",
			frameRows: slices.Repeat([]string{"ffffff"}, 4),
			region:    &Rect{Row: 0, Col: 0, Height: 2, Width: 3},
			boxLines:  []string{"bbbbb", "ccccc", "ddddd"},
			want:      []string{"bbbfff", "cccfff", "ffffff", "ffffff"},
			wantPlace: Placement{Row: 0, Col: 0, Height: 2, Width: 3},
		},
		{
			name:      "empty region is a no-op",
			frameRows: []string{"ffff"},
			region:    &Rect{},
			boxLines:  []string{"bb"},
			want:      []string{"ffff"},
			wantPlace: Placement{},
		},
	})
}

func TestRectCenter(t *testing.T) {
	t.Parallel()

	type (
		size  struct{ width, height int }
		point struct{ row, col int }
	)

	for _, tt := range []struct {
		name string
		rect Rect
		box  size
		want point
	}{
		{"even gaps", Rect{Height: 8, Width: 10}, size{width: 6, height: 4}, point{row: 2, col: 2}},
		{"odd gaps floor bias", Rect{Height: 7, Width: 7}, size{width: 2, height: 2}, point{row: 2, col: 2}},
		{"offset region", Rect{Row: 2, Col: 3, Height: 5, Width: 5}, size{width: 2, height: 2}, point{row: 3, col: 4}},
		{
			name: "box larger than region anchors top left",
			rect: Rect{Row: 1, Col: 1, Height: 3, Width: 3},
			box:  size{width: 4, height: 4},
			want: point{row: 1, col: 1},
		},
		{
			name: "negative region origin is clamped",
			rect: Rect{Row: -2, Col: -2, Height: 4, Width: 4},
			box:  size{width: 2, height: 2},
			want: point{row: 1, col: 1},
		},
		{"exact fit", Rect{Row: 4, Col: 5, Height: 3, Width: 3}, size{width: 3, height: 3}, point{row: 4, col: 5}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			row, col := tt.rect.Center(tt.box.width, tt.box.height)
			assert.Equal(t, tt.want.row, row, "row")
			assert.Equal(t, tt.want.col, col, "col")
		})
	}
}
