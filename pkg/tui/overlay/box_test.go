package overlay

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

// ansiReset is the ANSI reset the style pipeline appends to every line
// rendered with layout properties (borders, padding, width).
const ansiReset = "\x1b[m"

func toBytes(lines []string) [][]byte {
	out := make([][]byte, len(lines))

	for i, line := range lines {
		out[i] = []byte(line)
	}

	return out
}

func withReset(lines ...string) []string {
	out := make([]string, len(lines))

	for i, line := range lines {
		out[i] = line + ansiReset
	}

	return out
}

func assertBox(t *testing.T, box *Box, width int, rows []string) {
	t.Helper()

	assert.Equal(t, rows, rowStrings(box), "rendered box lines")
	assert.Equal(t, width, box.Width(), "box width in cells")
	assert.Equal(t, len(rows), box.Len(), "box height in lines")
}

func TestNewBoxBody(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		content   []string
		opts      []Option
		want      []string
		wantWidth int
	}{
		{
			name:      "empty content renders blank body line",
			opts:      []Option{WithWidth(6)},
			want:      withReset("┌────┐", "│    │", "└────┘"),
			wantWidth: 6,
		},
		{
			name:      "max width truncates content",
			content:   []string{"aaaaaa", "bb"},
			opts:      []Option{WithStyle(style.NewStyle()), WithMaxWidth(4)},
			want:      withReset("aaaa", "bb  "),
			wantWidth: 4,
		},
		{
			name:      "width pads and truncates content",
			content:   []string{"abc", "abcdefghij"},
			opts:      []Option{WithStyle(style.NewStyle()), WithWidth(6)},
			want:      withReset("abc   ", "abcdef"),
			wantWidth: 6,
		},
		{
			name:      "plain style draws title as body line",
			content:   []string{"a", "b"},
			opts:      []Option{WithStyle(style.NewStyle()), WithTitle("T")},
			want:      []string{"T", "a", "b"},
			wantWidth: 1,
		},
		{
			name:    "hidden border draws title as body line",
			content: []string{"a"},
			opts: []Option{
				WithStyle(style.NewStyle().Border(style.HiddenBorder()).Width(6)),
				WithTitle("T"),
			},
			want:      withReset("", "T   ", "a   ", ""),
			wantWidth: 4,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			box := NewBox(toBytes(tt.content), tt.opts...)
			assertBox(t, box, tt.wantWidth, tt.want)
		})
	}
}

func TestNewBoxTopBorder(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, top string
		opts      []Option
	}{
		{"no title", "┌────────┐", nil},
		{"bordered box with centered title", "┌   T    ┐", []Option{WithTitle("T")}},
		{"title left aligned", "┌ T      ┐", []Option{WithTitle("T"), WithTitleAlign(style.Left)}},
		{"title right aligned", "┌      T ┐", []Option{WithTitle("T"), WithTitleAlign(style.Right)}},
		{"title truncated to fit explicit width", "┌ abcd.. ┐", []Option{WithTitle("abcdefgh")}},
		{
			name: "title style padding counts toward the measured title width",
			top:  "┌   T    ┐",
			opts: []Option{WithTitle("T"), WithTitleStyle(style.NewStyle().Padding(0, 1))},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opts := append([]Option{WithWidth(10)}, tt.opts...)
			box := NewBox(toBytes([]string{"a"}), opts...)
			assertBox(t, box, 10, withReset(tt.top, "│a       │", "└────────┘"))
		})
	}
}

func TestNewBoxDerivedWidthFitsTitle(t *testing.T) {
	t.Parallel()

	box := NewBox(toBytes([]string{"a"}), WithTitle("Longer title"))
	assertBox(t, box, 16, withReset("┌ Longer title ┐", "│a             │", "└──────────────┘"))
}

func TestNewBoxDoesNotMutateContent(t *testing.T) {
	t.Parallel()

	content := toBytes([]string{"a", "bb"})
	snapshot := toBytes([]string{"a", "bb"})

	box := NewBox(content, WithWidth(5), WithTitle("T"))

	assert.Equal(t, snapshot, content, "content lines must not be mutated")

	content[0][0] = 'Z'

	assert.Equal(t, "│a  │"+ansiReset, string(box.Line(1)), "box must not alias caller content")
}
