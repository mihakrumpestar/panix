package viewport

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

func strLines(lines ...string) *buffer.LinesBuf {
	content := buffer.NewLinesBuf()
	for _, line := range lines {
		content.WriteString(line)
	}

	return content
}

func repeatLine(line string, count int) *buffer.LinesBuf {
	content := buffer.NewLinesBuf(len(line) * count)
	for range count {
		content.WriteString(line)
	}

	return content
}

// setTestContent consumes a one-use fixture. Only non-main inputs remain
// caller-owned after SetContentBuf.
func setTestContent(tb testing.TB, mdl *Viewport, content *buffer.LinesBuf) {
	tb.Helper()

	if !mdl.IsMain() {
		defer content.Release()
	}

	require.NoError(tb, mdl.SetContentBuf(content))
}

func syncTestContent(t *testing.T, mdl *Viewport, content *buffer.LinesBuf, width, height int) {
	t.Helper()

	if !mdl.IsMain() {
		defer content.Release()
	}

	require.NoError(t, mdl.SyncBuf(content, width, height))
}

func testScrollbar() Option {
	return WithScrollbar("█", "│", style.Color(""), style.Color(""))
}

func testViewport(tb testing.TB, width, height int, content *buffer.LinesBuf, options ...Option) Viewport {
	tb.Helper()

	vp := New(append([]Option{WithWidth(width), WithHeight(height)}, options...)...)
	setTestContent(tb, &vp, content)

	return vp
}

// viewportWithOptionalLines leaves content unset when lines is nil.
func viewportWithOptionalLines(t *testing.T, width, height int, lines []string, options ...Option) Viewport {
	t.Helper()

	mdl := New(append([]Option{WithWidth(width), WithHeight(height)}, options...)...)
	if lines != nil {
		setTestContent(t, &mdl, strLines(lines...))
	}

	return mdl
}

func assertViewSize(t *testing.T, rows *buffer.LinesBuf, width, height int, stage string) {
	t.Helper()

	require.Equal(t, height, rows.Len(), "%s: rendered row count", stage)

	for i := range rows.Len() {
		row := rows.Line(i)
		assert.NotContains(t, string(row), "\n", "%s: row %d contains a line break", stage, i)
		assert.Equal(t, width, style.CellWidth(row), "%s: row %d: %q", stage, i, row)
	}
}

func assertViewRows(t *testing.T, rows *buffer.LinesBuf, want ...string) {
	t.Helper()

	require.Equal(t, len(want), rows.Len(), "rendered row count")

	for i, line := range want {
		assert.Equal(t, line, string(rows.Line(i)), "rendered row %d", i)
	}
}

func TestNew(t *testing.T) {
	t.Parallel()

	mdl := New(WithWidth(80), WithHeight(24))
	assert.Equal(t, 80, mdl.Width())
	assert.Equal(t, 24, mdl.Height())
}

func TestSetContentBuf(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 10, strLines("a", "b", "c"))

	assert.Equal(t, 3, mdl.TotalLineCount())

	rows := mdl.Render()
	assertViewSize(t, rows, 80, 10, "new content")

	for i, want := range []string{"a", "b", "c"} {
		assert.Equal(t, want, strings.TrimSpace(string(rows.Line(i))), "content row %d", i)
	}
}

func TestSetContentBufKeepsScroll(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 3, strLines("l1", "l2", "l3", "l4", "l5"))
	mdl.SetYOffset(2)

	setTestContent(t, &mdl, strLines("a", "b", "c", "d", "e"))
	assert.Equal(t, 2, mdl.YOffset(), "YOffset should stay 2")

	setTestContent(t, &mdl, strLines("x", "y"))
	assert.Equal(t, 0, mdl.YOffset(), "YOffset should be 0 after shrink")
}

func TestWrappedViewportRefreshesChangedRows(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		change func(*buffer.LinesBuf)
		want   []string
	}{
		{
			name:   "replace first row in place",
			change: func(content *buffer.LinesBuf) { content.SetLine(0, []byte("new")) },
			want:   []string{"new   ", "two   "},
		},
		{
			name: "trim front and append back to the same length",
			change: func(content *buffer.LinesBuf) {
				content.TrimFront(1)
				content.WriteString("last")
			},
			want: []string{"two   ", "three "},
		},
		{
			name:   "restyle second row without changing its cell width",
			change: func(content *buffer.LinesBuf) { content.SetLine(1, []byte("\x1b[31mtwo\x1b[m")) },
			want:   []string{"first ", "\x1b[31mtwo\x1b[m   "},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := strLines("first", "two", "three", "four", "five")
			defer content.Release()

			mdl := New(WithWidth(6), WithHeight(2))
			require.NoError(t, mdl.SetContentBuf(content))
			assertViewRows(t, mdl.Render(), "first ", "two   ")

			tt.change(content)
			require.NoError(t, mdl.SetContentBuf(content))
			assertViewRows(t, mdl.Render(), tt.want...)
		})
	}
}

func normalizedMkfsProgressLines() []string {
	return []string{
		"mke2fs 1.47.3 (8-Jul-2025)",
		"Creating filesystem with 2620672 4k blocks and 655360 inodes",
		"Filesystem UUID: 54043d88-d299-4c12-a1e0-58fd38c381d0",
		"Superblock backups stored on blocks:",
		"Allocating group tables: done                            ",
		"Writing inode tables: done                            ",
		"Creating journal (16384 blocks): done",
		"Writing superblocks and filesystem accounting information: done",
		"",
		"Discarding device blocks: done                            ",
	}
}

func TestRenderedSize(t *testing.T) {
	t.Parallel()

	overflow := []string{"l1", "l2", "l3", "l4", "l5"}

	for _, tt := range []struct {
		name          string
		width, height int
		lines         []string
		options       []Option
	}{
		{"padded_content", 20, 3, []string{"short", "a bit longer line", "x"}, nil},
		{"ansi_content", 20, 3, []string{"\x1b[31mred\x1b[0m", "plain", "\x1b[1mbold\x1b[0m"}, nil},
		{"plain_overflow", 20, 3, overflow, nil},
		{"scrollbar_overflow", 20, 3, overflow, []Option{testScrollbar()}},
		{"border", 10, 4, []string{"line1", "line2"}, []Option{WithBorder("")}},
		{"border_and_scrollbar", 12, 5, []string{"a", "b", "c", "d", "e", "f", "g", "h"}, []Option{WithBorder(""), testScrollbar()}},
		{
			name:    "reserved_scrollbar_wide_content",
			width:   20,
			height:  5,
			lines:   []string{strings.Repeat("x", 20), "short", strings.Repeat("y", 20), ""},
			options: []Option{testScrollbar(), WithScrollbarReserve()},
		},
		// The terminal processor strips backspaces and expands tabs to four spaces
		// before the viewport receives these lines.
		{
			name:    "terminal_normalized/mkfs_progress",
			width:   80,
			height:  12,
			lines:   normalizedMkfsProgressLines(),
			options: []Option{WithBorder(""), testScrollbar()},
		},
		{
			name:   "terminal_normalized/backspace_progress",
			width:  60,
			height: 8,
			lines: []string{
				"normal line without backspaces",
				"progress: done                            ",
				"another normal line",
				"Writing tables: done                            ",
				"short",
				"end",
			},
			options: []Option{WithBorder("")},
		},
		{
			name:    "terminal_normalized/expanded_tabs",
			width:   40,
			height:  5,
			lines:   []string{"    indented with tab", "normal line", "prefix    suffix"},
			options: []Option{WithBorder("")},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, tt.width, tt.height, strLines(tt.lines...), tt.options...)
			assertViewSize(t, mdl.Render(), tt.width, tt.height, tt.name)
		})
	}
}

func TestViewHeightChanges(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 3, strLines("l1", "l2", "l3", "l4", "l5"))

	assertViewSize(t, mdl.Render(), 80, 3, "initial height")

	mdl.SetHeight(2)
	assertViewSize(t, mdl.Render(), 80, 2, "after shrinking")

	mdl.SetHeight(10)
	assertViewSize(t, mdl.Render(), 80, 10, "after growing")
}

func TestScrollPercent(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 3, strLines("line1", "line2", "line3", "line4", "line5"))

	assert.InDelta(t, float64(0), mdl.ScrollPercent(), 0.001, "ScrollPercent at top")

	mdl.GotoBottom()

	assert.InEpsilon(t, float64(1), mdl.ScrollPercent(), 0.001, "ScrollPercent at bottom")

	mdl.SetYOffset(1)

	pct := mdl.ScrollPercent()
	assert.True(t, pct > 0 && pct < 1, "ScrollPercent mid = %f, want between 0 and 1", pct)
}

func TestScrollPercentWithoutOverflow(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		lines []string
	}{
		{"short_content", []string{"a", "b"}},
		{"empty_content", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, 80, 10, strLines(tt.lines...))
			assert.InEpsilon(t, float64(1), mdl.ScrollPercent(), 0.001, "ScrollPercent without overflow")
		})
	}
}

func TestRenderedScrollPosition(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                string
		move                func(*Viewport)
		wantFirst, wantLast string
	}{
		{"initial_view", nil, "line1", ""},
		{"GotoBottom", (*Viewport).GotoBottom, "line3", "line5"},
		{"SetYOffset", func(mdl *Viewport) { mdl.SetYOffset(2) }, "line3", "line5"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, 80, 3, strLines("line1", "line2", "line3", "line4", "line5"))
			if tt.move != nil {
				tt.move(&mdl)
			}

			rows := mdl.Render()
			assertViewSize(t, rows, 80, 3, tt.name)
			assert.Equal(t, tt.wantFirst, strings.TrimSpace(string(rows.Line(0))), "first visible line")

			if tt.wantLast != "" {
				assert.Equal(t, tt.wantLast, strings.TrimSpace(string(rows.Line(2))), "last visible line")
			}
		})
	}
}

func TestContentShorterThanViewport(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 10, strLines("line1", "line2"))
	rows := mdl.Render()

	assertViewSize(t, rows, 80, 10, "short content")
	assert.True(t, strings.HasPrefix(string(rows.Line(0)), "line1"), "first row: %q", rows.Line(0))
}

func TestEmptyContent(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 10, strLines())
	assert.Equal(t, 0, mdl.TotalLineCount(), "TotalLineCount for empty")
}

func TestEmptyView(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		width int
		lines []string // nil leaves the content unset.
	}{
		{"empty_content", 80, []string{}},
		{"uninitialized", 80, nil},
		{"zero_width", 0, []string{"a", "b"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := viewportWithOptionalLines(t, tt.width, 10, tt.lines)
			assert.Equal(t, 0, mdl.Render().Len(), "expected no rendered rows")
		})
	}
}

func TestSetWidthPreservesContent(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 10, strLines("a", "b", "c"))
	mdl.SetWidth(40)

	assert.Equal(t, 3, mdl.TotalLineCount(), "after width change, TotalLineCount")
	assert.Equal(t, 40, mdl.Width())
}

func TestViewAtBottomWithResize(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 3, strLines("l1", "l2", "l3", "l4", "l5"))
	mdl.GotoBottom()

	mdl.SetHeight(10)

	assert.Equal(t, 2, mdl.YOffset(), "YOffset = %d, want 2 (was at bottom)", mdl.YOffset())

	mdl.SetHeight(3)
	assertViewSize(t, mdl.Render(), 80, 3, "after restoring height at bottom")
}

func TestStringWidth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  int
	}{
		{"hello", 5},
		{"\x1b[31mred\x1b[0m", 3},
		{"\x1b[1;32mgreen\x1b[0m", 5},
		{"", 0},
		{"no escapes", 10},
		{"\x1b[38;5;196mcolored\x1b[0m", 7},
		{"█", 1},
		{"│", 1},
		{"l1                 █", 20},
		{"hi       █", 10},
		{"\x1b[31m█\x1b[0m", 1},
		{"\x1b[34m│\x1b[0m", 1},
		{"📁", 2},
		{"📦💻", 4},
	}

	for _, tt := range tests {
		got := style.CellWidth([]byte(tt.input))
		assert.Equal(t, tt.want, got, "style.CellWidth(%q)", tt.input)
	}
}

func TestScrollOffsets(t *testing.T) {
	t.Parallel()

	type step struct {
		move  func(*Viewport)
		want  int
		after string
	}

	withArg := func(move func(*Viewport, int), n int) func(*Viewport) {
		return func(mdl *Viewport) { move(mdl, n) }
	}
	setOffset := func(n int) func(*Viewport) { return withArg((*Viewport).SetYOffset, n) }
	lines := []string{"l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9", "l10", "l11", "l12", "l13", "l14", "l15"}
	longLabels := []string{"line1", "line2", "line3", "line4", "line5"}

	for _, tt := range []struct {
		name   string
		height int
		lines  []string
		start  func(*Viewport)
		steps  []step
	}{
		{"line_down", 3, lines[:5], setOffset(0), []step{
			{withArg((*Viewport).ScrollDown, 1), 1, "scrolling down one line"},
			{withArg((*Viewport).ScrollDown, 10), 2, "scrolling down ten lines (clamped)"},
		}},
		{"line_up", 3, lines[:5], setOffset(2), []step{
			{withArg((*Viewport).ScrollUp, 1), 1, "scrolling up one line"},
			{withArg((*Viewport).ScrollUp, 10), 0, "scrolling up ten lines (clamped)"},
		}},
		{"PageDown", 3, lines[:10], setOffset(0), []step{{(*Viewport).PageDown, 3, "PageDown from 0"}}},
		{"PageUp", 3, lines[:10], setOffset(5), []step{{(*Viewport).PageUp, 2, "PageUp from 5"}}},
		{"HalfPageDown", 10, lines, setOffset(0), []step{{(*Viewport).HalfPageDown, 5, "HalfPageDown from 0"}}},
		{"HalfPageUp", 10, lines, setOffset(5), []step{{(*Viewport).HalfPageUp, 0, "HalfPageUp from 5"}}},
		{"GotoBottom_short_content", 10, []string{"a", "b"}, nil, []step{{(*Viewport).GotoBottom, 0, "GotoBottom"}}},
		{"SetYOffset_clamped", 3, longLabels, nil, []step{
			{setOffset(100), 2, "positive offset clamp"},
			{setOffset(-5), 0, "negative offset clamp"},
		}},
		{"SetYOffset_beyond_content", 3, longLabels[:2], nil, []step{{setOffset(10), 0, "setting offset beyond content"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, 80, tt.height, strLines(tt.lines...))
			if tt.start != nil {
				tt.start(&mdl)
			}

			for _, step := range tt.steps {
				step.move(&mdl)
				assert.Equal(t, step.want, mdl.YOffset(), "YOffset after %s", step.after)
			}
		})
	}
}

func TestAtTopAtBottom(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 80, 3, strLines("l1", "l2", "l3", "l4", "l5"))
	assert.True(t, mdl.AtTop(), "should be at top initially")

	mdl.GotoBottom()

	assert.True(t, mdl.AtBottom(), "should be at bottom after GotoBottom")

	mdl.SetYOffset(1)

	assert.False(t, mdl.AtTop() || mdl.AtBottom(), "should be neither top nor bottom in the middle")
}

// assertUnborderedScrollbar checks each row; the track glyph doubles as a border glyph.
func assertUnborderedScrollbar(t *testing.T, rows *buffer.LinesBuf, width, height int, visible bool, stage string) {
	t.Helper()

	assertViewSize(t, rows, width, height, stage)

	for i := range rows.Len() {
		line := string(rows.Line(i))
		hasScrollbar := strings.Contains(line, "█") || strings.Contains(line, "│")
		assert.Equal(t, visible, hasScrollbar, "%s: scrollbar visibility in row %d: %q", stage, i, line)
	}
}

func scrollbarThumbRows(rows *buffer.LinesBuf) []int {
	var thumbRows []int

	for i := range rows.Len() {
		if strings.Contains(string(rows.Line(i)), "█") {
			thumbRows = append(thumbRows, i)
		}
	}

	return thumbRows
}

func assertScrollbarFrame(t *testing.T, rows *buffer.LinesBuf, width, height int, stage string) {
	t.Helper()

	assertViewSize(t, rows, width, height, stage)
	assert.Contains(t, buffer.LinesBufToStringForTests(rows), "█", "%s: missing scrollbar thumb", stage)
}

func TestScrollbarThumb(t *testing.T) {
	t.Parallel()

	numbered := func() *buffer.LinesBuf {
		return strLines("l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9")
	}

	for _, tt := range []struct {
		name                  string
		height                int
		content               func() *buffer.LinesBuf
		atBottom              bool
		want, wantAfterScroll []int
	}{
		{"top", 3, numbered, false, []int{0}, nil},
		{"bottom", 3, numbered, true, []int{2}, nil},
		{"taller_view", 10, func() *buffer.LinesBuf { return repeatLine("line", 30) }, false, []int{0, 1, 2}, nil},
		{"moves_after_scroll", 5, func() *buffer.LinesBuf { return repeatLine("line", 20) }, false, []int{0}, []int{1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, 20, tt.height, tt.content(), testScrollbar())
			if tt.atBottom {
				mdl.GotoBottom()
			}

			assert.Equal(t, tt.want, scrollbarThumbRows(mdl.Render()), "thumb rows at starting position")

			if tt.wantAfterScroll != nil {
				mdl.SetYOffset(5)
				assert.Equal(t, tt.wantAfterScroll, scrollbarThumbRows(mdl.Render()), "thumb rows after scrolling to offset 5")
			}
		})
	}
}

func TestScrollbarWithANSIStyles(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 20, 3, strLines("l1", "l2", "l3", "l4", "l5"), WithScrollbar("█", "│", "1", "4"))
	rows := mdl.Render()
	assertViewSize(t, rows, 20, 3, "styled scrollbar")

	thumb, track := string(rows.Line(0)), string(rows.Line(1))
	assert.True(t, strings.Contains(thumb, "█") && strings.Contains(thumb, "\x1b["), "row 0 missing styled red thumb: %q", thumb)
	assert.True(t, strings.Contains(track, "│") && strings.Contains(track, "\x1b["), "row 1 missing styled blue track: %q", track)
}

func TestScrollbarVisibility(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		width, height int
		lines         []string
		visible       bool
	}{
		{"overflow_with_fill_lines", 10, 5, []string{"l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8"}, true},
		{"fits_three_lines", 20, 10, []string{"l1", "l2", "l3"}, false},
		{"fits_two_lines", 20, 10, []string{"a", "b"}, false},
		{"exact_fit", 20, 5, []string{"l1", "l2", "l3", "l4", "l5"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, tt.width, tt.height, strLines(tt.lines...), testScrollbar())
			assertUnborderedScrollbar(t, mdl.Render(), tt.width, tt.height, tt.visible, tt.name)
		})
	}
}

func TestRenderedRows(t *testing.T) {
	t.Parallel()

	const (
		wideWidth  = 540
		emptyWidth = 1200
		wideGlyph  = "\x1b[31m\u754c\x1b[0m"
	)

	lines := []string{"line1", "line2", "line3", "line4"}
	wideBorder := strings.Repeat("─", emptyWidth-2)
	wideBlank := "│" + strings.Repeat(" ", emptyWidth-2) + "│"

	for _, tt := range []struct {
		name          string
		width, height int
		lines         []string
		options       []Option
		want          []string
	}{
		{"border_basic", 6, 3, []string{"AB"}, []Option{WithBorder("")},
			[]string{"╭────╮", "│AB  │", "╰────╯"}},
		{"bordered_scrollbar/exact_fit", 12, 5, lines[:3], []Option{WithBorder(""), testScrollbar()},
			[]string{"╭──────────╮", "│line1     │", "│line2     │", "│line3     │", "╰──────────╯"}},
		{"bordered_scrollbar/overflows_by_one", 12, 5, lines, []Option{WithBorder(""), testScrollbar()},
			[]string{"╭──────────╮", "│line1    █│", "│line2    █│", "│line3    ││", "╰──────────╯"}},
		{"empty_main/unbordered", 6, 4, nil, []Option{WithMain(), testScrollbar(), WithScrollbarReserve()},
			[]string{"      ", "      ", "      ", "      "}},
		{"empty_main/bordered", 6, 4, nil, []Option{WithMain(), testScrollbar(), WithScrollbarReserve(), WithBorder("")},
			[]string{"╭────╮", "│    │", "│    │", "╰────╯"}},
		{"wide_content", wideWidth, 2, []string{"short", wideGlyph}, nil,
			[]string{"short" + strings.Repeat(" ", wideWidth-len("short")), wideGlyph + strings.Repeat(" ", wideWidth-2)}},
		{"wide_empty_main", emptyWidth, 4, nil, []Option{WithMain(), testScrollbar(), WithBorder("")},
			[]string{"╭" + wideBorder + "╮", wideBlank, wideBlank, "╰" + wideBorder + "╯"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := viewportWithOptionalLines(t, tt.width, tt.height, tt.lines, tt.options...)
			rows := mdl.Render()
			assertViewSize(t, rows, tt.width, tt.height, tt.name)
			assertViewRows(t, rows, tt.want...)
		})
	}
}

func TestContentWidth(t *testing.T) {
	t.Parallel()

	fits := []string{"a", "b"}
	border := []Option{WithBorder("")}
	scrollbar := []Option{testScrollbar()}
	both := []Option{WithBorder(""), testScrollbar()}

	for _, tt := range []struct {
		name          string
		width, height int
		lines         []string
		options       []Option
		want          int
	}{
		{"plain", 20, 3, nil, nil, 20},
		{"plain_scrollbar_fits", 20, 3, fits, scrollbar, 20},
		{"plain_scrollbar_overflows", 20, 3, []string{"a", "b", "c", "d", "e"}, scrollbar, 18},
		{"bordered", 10, 3, nil, border, 8},
		{"bordered_scrollbar_fits", 10, 5, fits, both, 8},
		{"bordered_scrollbar_overflows", 10, 5, []string{"a", "b", "c", "d", "e", "f"}, both, 6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := viewportWithOptionalLines(t, tt.width, tt.height, tt.lines, tt.options...)
			assert.Equal(t, tt.want, mdl.ContentWidth(), "ContentWidth")
		})
	}
}

func TestScrollbarLineComposition(t *testing.T) {
	t.Parallel()

	const width, height = 10, 3

	for _, tt := range []struct {
		name  string
		lines []string
	}{
		{"long_overflow_rows", []string{"hi", "there", "x", "overflow1", "overflow2"}},
		{"short_overflow_rows", []string{"hi", "there", "x", "y", "z"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, width, height, strLines(tt.lines...), testScrollbar())
			rows := mdl.Render()
			assertViewSize(t, rows, width, height, "content and scrollbar")

			for rowIndex := range rows.Len() {
				line := string(rows.Line(rowIndex))
				start := strings.LastIndex(line, " ")

				if assert.GreaterOrEqual(t, start, 0, "row %d has no scrollbar separator: %q", rowIndex, line) {
					content, bar := line[:start], line[start:]
					assert.Equal(t, width-scrollbarColWidth, style.CellWidth([]byte(content)), "row %d: content=%q full=%q", rowIndex, content, line)
					assert.True(t, bar == " █" || bar == " │", "row %d has unexpected scrollbar cell %q", rowIndex, bar)
				}
			}
		})
	}
}

func TestBorderScrolling(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 8, 5, strLines("a", "b", "c", "d", "e", "f"), WithBorder(""))
	assert.False(t, mdl.AtBottom(), "should not be at bottom")

	mdl.ScrollDown(3)

	assert.True(t, mdl.AtBottom(), "should be at bottom after scrolling 3, yOffset=%d, maxYOffset=%d", mdl.YOffset(), mdl.linesLen-3)

	rows := mdl.Render()
	assertViewSize(t, rows, 8, 5, "after scrolling to bottom")
	assert.Equal(t, "│d     │", string(rows.Line(1)), "first content row after scrolling")
}

func TestBorderStyled(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 6, 3, strLines("AB"), WithBorder("1"))
	rows := mdl.Render()
	assertViewSize(t, rows, 6, 3, "styled border")

	for i, glyph := range []string{"╭", "│", "╰"} {
		line := string(rows.Line(i))
		assert.True(t, strings.HasPrefix(line, "\x1b[") && strings.Contains(line, glyph), "row %d missing styled %q: %q", i, glyph, line)
	}
}

func TestBorderIsBordered(t *testing.T) {
	t.Parallel()

	mdl := New(WithWidth(10), WithHeight(3), WithBorder(""))
	assert.True(t, mdl.IsBordered(), "IsBordered should be true")

	mdl2 := New(WithWidth(10), WithHeight(3))
	assert.False(t, mdl2.IsBordered(), "IsBordered should be false")
}

func TestBorderOverheadFunc(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 2, BorderOverhead())
}

func TestScrollbarWidthWhenContentChanges(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 20, 10, strLines("short", "content"), testScrollbar())
	assertViewSize(t, mdl.Render(), 20, 10, "content fits")

	setTestContent(t, &mdl, strLines("l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9", "l10", "l11", "l12"))
	assertViewSize(t, mdl.Render(), 20, 10, "content overflows")
}

func TestScrollbarFrame(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		width, height int
		line          string
		lineCount     int
		bordered      bool
		allOffsets    bool
	}{
		{"every_offset/plain", 20, 5, "line", 30, false, true},
		{"every_offset/bordered", 16, 6, "x", 20, true, true},
		{"ends/plain_lines", 20, 5, "line", 20, false, false},
		{"ends/bordered_lines", 14, 6, "x", 20, true, false},
		{"ends/plain_wrapped", 10, 3, strings.Repeat("abcdefghij", 5), 1, false, false},
		{"ends/bordered_wrapped", 14, 6, strings.Repeat("x", 50), 1, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			options := []Option{testScrollbar()}
			if tt.bordered {
				options = append(options, WithBorder(""))
			}

			mdl := testViewport(t, tt.width, tt.height, repeatLine(tt.line, tt.lineCount), options...)
			if !tt.allOffsets {
				contentHeight := tt.height
				if tt.bordered {
					contentHeight -= 2
				}

				require.Greater(t, mdl.TotalLineCount(), contentHeight, "expected content to overflow")
				assertScrollbarFrame(t, mdl.Render(), tt.width, tt.height, "at top")

				mdl.GotoBottom()
				assertScrollbarFrame(t, mdl.Render(), tt.width, tt.height, "at bottom")

				return
			}

			for offset := 0; offset <= mdl.maxYOffset(); offset++ {
				mdl.SetYOffset(offset)

				rows := mdl.Render()
				stage := fmt.Sprintf("yOffset=%d", offset)
				assertScrollbarFrame(t, rows, tt.width, tt.height, stage)

				if tt.bordered {
					top, bottom := rows.Line(0), rows.Line(tt.height-1)
					assert.True(t, strings.HasPrefix(string(top), "╭"), "%s: missing top-left border in %q", stage, top)
					assert.True(t, strings.HasPrefix(string(bottom), "╰"), "%s: missing bottom-left border in %q", stage, bottom)
				}
			}
		})
	}
}

func TestScrollbarWrapping(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                string
		width, height       int
		line                string
		wantMaxWrappedWidth int // Zero means the line fits without wrapping.
		options             []Option
	}{
		{"fits/plain", 10, 3, "abcdefghij", 0, nil},
		{"fits/bordered", 14, 6, strings.Repeat("x", 12), 0, []Option{WithBorder("")}},
		{"overflows/plain", 10, 3, strings.Repeat("abcdefghij", 5), 8, nil},
		{"overflows/bordered", 14, 6, strings.Repeat("x", 60), 10, []Option{WithBorder("")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mdl := testViewport(t, tt.width, tt.height, strLines(tt.line), append([]Option{testScrollbar()}, tt.options...)...)
			if tt.wantMaxWrappedWidth == 0 {
				assert.Equal(t, 1, mdl.TotalLineCount(), "short content should not rewrap")

				return
			}

			assert.GreaterOrEqual(t, mdl.TotalLineCount(), 5, "long content should wrap at scrollbar width")

			for i := range mdl.TotalLineCount() {
				line := mdl.line(i)
				assert.LessOrEqual(t, style.CellWidth(line), tt.wantMaxWrappedWidth, "wrapped line %d: %q", i, line)
			}

			assertViewSize(t, mdl.Render(), tt.width, tt.height, "wrapped content")
		})
	}
}

func TestScrollbarNoScrollbarOptionStillFullWidth(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 20, 5, repeatLine(strings.Repeat("x", 20), 20))
	assertViewSize(t, mdl.Render(), 20, 5, "full-width rows without scrollbar")
}

func TestScrollbarOnLogRows(t *testing.T) {
	t.Parallel()

	const width, height = 80, 10

	for _, tt := range []struct {
		name          string
		title, detail string
		options       []Option
	}{
		{
			name:   "plain",
			title:  "=== Build Logs ===",
			detail: strings.Repeat("y", width-6),
		},
		{
			name:    "ansi_reserved",
			title:   "\x1b[1m=== Build Logs ===\x1b[0m",
			detail:  "\x1b[1mentity\x1b[0m" + strings.Repeat("y", width-20),
			options: []Option{WithScrollbarReserve()},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := repeatLine(strings.Repeat("x", width-2), 3)
			content.WriteString(tt.title)
			content.EmptyLine()

			for range 5 {
				content.WriteString(tt.detail)
			}

			tail := strings.Repeat("z", width-2)
			for range 20 {
				content.WriteString(tail)
			}

			content.EmptyLine()

			mdl := New(append([]Option{WithWidth(width), WithHeight(height), testScrollbar()}, tt.options...)...)
			mdl.SetWidth(width)
			mdl.SetHeight(height)
			setTestContent(t, &mdl, content)

			t.Logf("TotalLineCount=%d contentH=%d ContentWidth=%d", mdl.TotalLineCount(), height, mdl.ContentWidth())
			require.Greater(t, mdl.TotalLineCount(), height, "expected log content to overflow")
			assertUnborderedScrollbar(t, mdl.Render(), width, height, true, "log view")
		})
	}
}

func TestScrollbarReserveContentFits(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 20, 10, strLines("short content"), testScrollbar(), WithScrollbarReserve())
	require.LessOrEqual(t, mdl.TotalLineCount(), 10, "content should fit")
	assertViewSize(t, mdl.Render(), 20, 10, "reserved scrollbar, fitting content")
}

func TestScrollbarReserveWidthMatchesOverflow(t *testing.T) {
	t.Parallel()

	mdl := testViewport(t, 20, 3, strLines("short"), testScrollbar(), WithScrollbarReserve())
	cwFits := mdl.ContentWidth()

	setTestContent(t, &mdl, strLines(strings.Repeat("x", 200)))
	cwOverflows := mdl.ContentWidth()

	assert.Equal(t, cwFits, cwOverflows, "ContentWidth changed: fits=%d overflows=%d, should be same with scrollbarReserve", cwFits, cwOverflows)
}

func TestScrollbarReserveSyncItemSequence(t *testing.T) {
	t.Parallel()

	const width, height = 20, 5

	mdl := New(WithWidth(width), WithHeight(height), testScrollbar(), WithScrollbarReserve())
	replaceItem := func(content *buffer.LinesBuf) *buffer.LinesBuf {
		t.Helper()

		mdl.SetWidth(width)
		mdl.SetHeight(height)
		setTestContent(t, &mdl, content)
		mdl.SetHeight(height)

		return mdl.Render()
	}

	rows := replaceItem(strLines("line1", "line2", "line3", ""))

	t.Logf("ContentWidth=%d TotalLines=%d contentH=%d", mdl.ContentWidth(), mdl.TotalLineCount(), height)
	assertViewSize(t, rows, width, height, "initial item")

	longContent := repeatLine(strings.Repeat("z", width-2), 20)
	longContent.EmptyLine()
	assertUnborderedScrollbar(t, replaceItem(longContent), width, height, true, "overflow item")
}

func TestNonMainViewportRetainsCallerOwnership(t *testing.T) {
	t.Parallel()

	mdl := New(WithWidth(20), WithHeight(5), testScrollbar())

	content := strLines(strings.Repeat("x", 500))
	defer content.Release()

	require.NoError(t, mdl.SetContentBuf(content), "non-main viewport should not error")
	assert.NotSame(t, content, mdl.linesBuf)
	assert.Equal(t, 1, content.Len(), "wrapping must not change the caller's line count")
}

func TestSyncDimensions(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		initialHeight int
		width, height int
		lines         []string
		options       []Option
		wantHeight    int
		wantOffset    int
	}{
		{
			name:          "fixed_height",
			initialHeight: 5,
			width:         24,
			height:        5,
			lines:         []string{"line1", "line2", "line3"},
			wantHeight:    5,
			wantOffset:    0,
		},
		{
			name:          "auto_below_max",
			initialHeight: 1,
			width:         20,
			lines:         []string{"line1", "line2"},
			options:       []Option{WithMaxHeight(3), WithBorder("")},
			wantHeight:    4, // Two content rows plus the border.
			wantOffset:    0,
		},
		{
			name:          "auto_clamped_to_max",
			initialHeight: 1,
			width:         20,
			lines:         []string{"line1", "line2", "line3", "line4", "line5"},
			options:       []Option{WithMaxHeight(2), WithBorder("")},
			wantHeight:    4, // At most two content rows plus the border.
			wantOffset:    3,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opts := append([]Option{WithWidth(20), WithHeight(tt.initialHeight), testScrollbar()}, tt.options...)
			mdl := New(opts...)
			syncTestContent(t, &mdl, strLines(tt.lines...), tt.width, tt.height)

			assert.Equal(t, tt.width, mdl.Width(), "width after Sync")
			assert.Equal(t, tt.wantHeight, mdl.Height(), "height after Sync with %d content rows", len(tt.lines))
			assert.Equal(t, tt.wantOffset, mdl.YOffset(), "YOffset after Sync")
		})
	}
}

func TestSyncAutoScrollToBottom(t *testing.T) {
	t.Parallel()

	mdl := New(WithWidth(20), WithHeight(3), testScrollbar())

	syncTestContent(t, &mdl, strLines("line1", "line2", "line3", "line4", "line5"), 20, 0)
	assert.InEpsilon(t, float64(1), mdl.ScrollPercent(), 0.001, "should be at bottom after initial Sync, got %.2f", mdl.ScrollPercent())

	syncTestContent(t, &mdl, strLines("line1", "line2", "line3", "line4", "line5", "line6", "line7"), 20, 0)

	assert.InEpsilon(t, float64(1), mdl.ScrollPercent(), 0.001, "should stay at bottom after Sync, got %.2f", mdl.ScrollPercent())
}

func autoHeightWithPendingShrink(t *testing.T) Viewport {
	t.Helper()

	mdl := New(WithWidth(20), testScrollbar(), WithMaxHeight(5), WithBorder(""))
	syncTestContent(t, &mdl, strLines("line1", "line2", "line3"), 20, 0)
	assert.Equal(t, 5, mdl.Height(), "3 content lines + border")
	assert.False(t, mdl.PendingShrink(), "no shrink is pending while content fills the box")

	syncTestContent(t, &mdl, strLines("line1"), 20, 0)
	assert.Equal(t, 5, mdl.Height(), "auto height must hold while a shrink is not allowed")
	require.True(t, mdl.PendingShrink(), "smaller content must be reported as a pending shrink")

	return mdl
}

func TestSyncAutoHeightShrink(t *testing.T) {
	t.Parallel()

	t.Run("allowed", func(t *testing.T) {
		t.Parallel()

		mdl := autoHeightWithPendingShrink(t)
		mdl.AllowShrink()

		syncTestContent(t, &mdl, strLines("line1"), 20, 0)
		assert.Equal(t, 3, mdl.Height(), "1 content line + border after the shrink is allowed")
		assert.False(t, mdl.PendingShrink(), "released height must no longer be pending")
	})

	t.Run("cancelled_by_growth", func(t *testing.T) {
		t.Parallel()

		mdl := autoHeightWithPendingShrink(t)
		syncTestContent(t, &mdl, strLines("line1", "line2", "line3"), 20, 0)
		assert.Equal(t, 5, mdl.Height(), "height after growing back to the held size")
		assert.False(t, mdl.PendingShrink(), "growing back to the held height must cancel the pending shrink")
	})

	t.Run("explicit_height_restarts_auto", func(t *testing.T) {
		t.Parallel()

		mdl := autoHeightWithPendingShrink(t)
		syncTestContent(t, &mdl, strLines("line1"), 20, 2)
		assert.Equal(t, 2, mdl.Height(), "explicit height wins over the auto hold")

		syncTestContent(t, &mdl, strLines("line1"), 20, 0)
		assert.Equal(t, 3, mdl.Height(), "auto height starts fresh after an explicit size")
	})
}

func TestSyncMainNoAutoScroll(t *testing.T) {
	t.Parallel()

	mdl := New(WithWidth(20), WithHeight(3), WithMain(), testScrollbar())
	t.Cleanup(mdl.releaseLinesBuf)

	initial := strLines("line1", "line2", "line3")
	require.NoError(t, mdl.SyncBuf(initial, 20, 3))
	assert.Same(t, initial, mdl.linesBuf, "main viewport adopts its input")
	_ = mdl.Render()
	mdl.SetYOffset(0)

	require.NoError(t, mdl.SyncBuf(strLines("line1", "updated line2", "line3", "line4", "line5"), 20, 3))

	assert.Equal(t, 0, mdl.YOffset(), "main viewport should not auto-scroll, got yOffset=%d", mdl.YOffset())

	rows := mdl.Render()
	assertViewSize(t, rows, 20, 3, "main view after Sync")
	assert.Contains(t, string(rows.Line(1)), "updated line2", "updated content at the original offset")
}

func activationLogLines() *buffer.LinesBuf {
	return strLines(
		"setting up /etc...",
		"reloading user units for krumpy-miha...",
		"restarting the following user units: nixos-activation.service",
		"reloading user units for root...",
		"restarting the following user units: nixos-activation.service",
		"restarting sysinit-reactivation.target",
		"the following new units were started: NetworkManager-dispatcher.service",
	)
}

func TestResizeWrappingPreservesLineWidth(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		from, to []int
	}{
		{"80_to_62", []int{80}, []int{62}},
		{"sweep", []int{50, 60, 70, 80}, []int{40, 50, 55, 60, 62, 65, 70, 75, 80}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := activationLogLines()
			defer content.Release()

			for _, startWidth := range tt.from {
				for _, targetWidth := range tt.to {
					stage := fmt.Sprintf("resize from %d to %d", startWidth, targetWidth)
					mdl := New(WithWidth(startWidth), WithHeight(15), WithBorder(""), testScrollbar())
					require.NoError(t, mdl.SetContentBuf(content), "%s: initial content", stage)
					_ = mdl.Render()

					require.NoError(t, mdl.SyncBuf(content, targetWidth, 15), "%s: SyncBuf", stage)
					assertViewSize(t, mdl.Render(), targetWidth, 15, stage)
				}
			}
		})
	}
}

// TestViewportContentOverrideConsistency checks updated content and line
// widths after replacing overflowed content in a non-main viewport.
func TestViewportContentOverrideConsistency(t *testing.T) {
	t.Parallel()

	var original, replacement []string
	for i, ordinal := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"} {
		original = append(original, "line "+ordinal+" that is here")

		line := "REPLACED line " + ordinal
		if i < 2 {
			line += " xx"
		}

		replacement = append(replacement, line)
	}

	// Frame 1: content that overflows (scrollbar active).
	mdl := testViewport(t, 80, 8, strLines(original...), WithBorder(""), testScrollbar())
	_ = mdl.Render()

	// Frame 2: replace the content with the same line count.
	setTestContent(t, &mdl, strLines(replacement...))
	rendered := mdl.Render()
	assertViewSize(t, rendered, 80, 8, "replacement frame (stale padding from frame 1?)")
	assert.Contains(t, string(rendered.Line(1)), "REPLACED line one xx", "first replaced content row")
}
