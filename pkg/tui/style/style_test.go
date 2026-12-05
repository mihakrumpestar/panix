package style

import (
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSGRReset = "\x1b[m"

func TestStyleAttributes(t *testing.T) {
	t.Parallel()

	original := NewStyle()
	bold := original.Bold(true)
	faint := original.Faint(true)

	assert.Equal(t, Style{}, original, "NewStyle produces a zero value that setters don't mutate")
	assert.True(t, bold.bold)
	assert.True(t, faint.faint)
	assert.Empty(t, original.Bytes())
	assert.Equal(t, "\x1b[1m\x1b[m", string(bold.Bytes()))
	assert.Equal(t, "\x1b[2m\x1b[m", string(faint.Bytes()))
}

func TestStyleColors(t *testing.T) {
	t.Parallel()

	const (
		red     = Color("#FF0000")
		green   = Color("#00FF00")
		redFG   = "\x1b[38;2;255;0;0m"
		greenBG = "\x1b[48;2;0;255;0m"
	)

	foreground := NewStyle().Foreground(red)
	assert.Equal(t, redFG+testSGRReset, string(foreground.Bytes()))

	sty := foreground.Background(green)
	assert.Equal(t, red, sty.GetForeground())
	assert.Equal(t, green, sty.GetBackground())
	assert.Equal(t, redFG, string(sty.fgPrefix))
	assert.Equal(t, greenBG, string(sty.bgPrefix))
	assert.Equal(t, redFG+greenBG+testSGRReset, string(sty.Bytes()))
}

func TestStyleRenderFaint(t *testing.T) {
	t.Parallel()

	faint := NewStyle().Faint(true)
	tests := []struct {
		name string
		sty  Style
		line string
		want string
	}{
		{"wraps the line", faint, "dim me", "\x1b[2mdim me\x1b[m"},
		{"replays after a reset", faint, "a\x1b[mb", "\x1b[2ma\x1b[m\x1b[2mb\x1b[m"},
		{"combines with foreground", faint.Foreground(Color("#FF0000")), "x", "\x1b[38;2;255;0;0m\x1b[2mx\x1b[m"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := tt.sty.RenderLine([]byte(tt.line))

			assert.Equal(t, tt.want, string(got))
			assert.Equal(t, string(StripANSI([]byte(tt.line))), string(StripANSI(got)),
				"faint must not change visible content")
		})
	}
}

func TestStyleRenderRows(t *testing.T) {
	t.Parallel()

	const cyan = "\x1b[38;2;139;233;253m"

	plain := NewStyle()
	colored := plain.Foreground(Color("#8BE9FD"))
	assert.Nil(t, renderForTest(t, plain).Lines())

	for _, tt := range []struct {
		name string
		sty  Style
		rows []string
		want []string
	}{
		{"plain", plain, []string{"hello"}, []string{"hello"}},
		{"foreground", colored, []string{"hello"}, []string{cyan + "hello" + testSGRReset}},
		{"multiple rows", colored, []string{"line1", "line2"}, []string{cyan + "line1" + testSGRReset, cyan + "line2" + testSGRReset}},
		{"embedded newline", colored, []string{"line1\nline2"}, []string{cyan + "line1\nline2" + testSGRReset}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertRows(t, renderForTest(t, tt.sty, tt.rows...), tt.want...)
		})
	}
}

func TestStylePadding(t *testing.T) {
	t.Parallel()

	uniform := NewStyle().Padding(2, 3)
	assert.Equal(t, [4]int{2, 3, 2, 3}, [4]int{uniform.padTop, uniform.padRight, uniform.padBottom, uniform.padLeft})

	individual := NewStyle().PaddingTop(1).PaddingRight(2).PaddingBottom(3).PaddingLeft(4)
	assert.Equal(t, [4]int{1, 2, 3, 4}, [4]int{individual.padTop, individual.padRight, individual.padBottom, individual.padLeft})

	horizontal := NewStyle().Width(10).Padding(0, 2)
	assertRows(t, renderForTest(t, horizontal, "hi"), "  hi      \x1b[m")

	vertical := NewStyle().Width(5).PaddingTop(1).PaddingBottom(1)
	assertRows(t, renderForTest(t, vertical, "hi"), "     \x1b[m", "hi   \x1b[m", "     \x1b[m")
}

func TestStyleAlign(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		pos  Position
		want string
	}{
		{"left", Left, "hi        \x1b[m"},
		{"center", Center, "    hi    \x1b[m"},
		{"right", Right, "        hi\x1b[m"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sty := NewStyle().Width(10).Align(tt.pos)
			assert.InDelta(t, float64(tt.pos), float64(sty.GetAlign()), 0)
			assertRows(t, renderForTest(t, sty, "hi"), tt.want)
		})
	}
}

func TestStyleRenderBorders(t *testing.T) {
	t.Parallel()

	brd := NormalBorder()
	base := NewStyle().Width(5)

	for _, tt := range []struct {
		name  string
		flags []bool
		sides BorderSides
		want  []string
	}{
		{
			name:  "all sides",
			sides: BorderSides{Top: true, Right: true, Bottom: true, Left: true},
			want:  []string{"┌───┐\x1b[m", "│hi │\x1b[m", "└───┘\x1b[m"},
		},
		{
			name:  "top only",
			flags: []bool{true, false, false, false},
			sides: BorderSides{Top: true},
			want:  []string{"┌─────┐\x1b[m", "hi   \x1b[m"},
		},
		{
			name:  "top and bottom",
			flags: []bool{true, false, true, false},
			sides: BorderSides{Top: true, Bottom: true},
			want:  []string{"┌─────┐\x1b[m", "hi   \x1b[m", "└─────┘\x1b[m"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sty := base.Border(brd, tt.flags...)
			got, sides := sty.GetBorder()
			assert.True(t, sty.hasBorder)
			assert.Equal(t, brd, got)
			assert.Equal(t, tt.sides, sides)
			assertRows(t, renderForTest(t, sty, "hi"), tt.want...)
		})
	}
}

func TestStyleRenderBorderColors(t *testing.T) {
	t.Parallel()

	const (
		red    = "\x1b[38;2;255;0;0m"
		green  = "\x1b[38;2;0;255;0m"
		blue   = "\x1b[38;2;0;0;255m"
		yellow = "\x1b[38;2;255;255;0m"
		closed = testSGRReset + testSGRReset
	)

	base := NewStyle().Width(5).Border(NormalBorder())
	all := base.BorderForeground(Color("#FF0000"))
	edges := base.BorderTopForeground(Color("#FF0000")).
		BorderRightForeground(Color("#00FF00")).
		BorderBottomForeground(Color("#0000FF")).
		BorderLeftForeground(Color("#FFFF00"))

	assertRows(t, renderForTest(t, all, "hi"),
		red+"┌───┐"+closed, red+"│"+testSGRReset+"hi "+red+"│"+closed, red+"└───┘"+closed)
	assertRows(t, renderForTest(t, edges, "hi"),
		red+"┌───┐"+closed, yellow+"│"+testSGRReset+"hi "+green+"│"+closed, blue+"└───┘"+closed)
}

func TestStyleWidth(t *testing.T) {
	t.Parallel()

	const longText = "hello world and more"

	uncapped := NewStyle().Width(20).MaxWidth(40)
	assert.Equal(t, 20, uncapped.GetWidth())
	assert.Equal(t, 40, uncapped.maxWidth)

	capped := uncapped.MaxWidth(10)

	for _, tt := range []struct {
		name  string
		sty   Style
		line  string
		width int
		want  []string
	}{
		{"max width alone", NewStyle().MaxWidth(5), "hello world", 5, []string{"hello\x1b[m"}},
		{"long content clips", capped, longText, 10, []string{"hello worl\x1b[m"}},
		{"short content pads to the cap", capped.Width(30), "hi", 10, []string{"hi        \x1b[m"}},
		{"border counts toward width", capped.Border(RoundedBorder()), longText, 10,
			[]string{"╭────────╮\x1b[m", "│hello wo│\x1b[m", "╰────────╯\x1b[m"}},
		{"padding counts toward width", capped.Padding(0, 1), longText, 10, []string{" hello wor\x1b[m"}},
		{"equal width and max width", NewStyle().Width(10).MaxWidth(10), "hi", 10, []string{"hi        \x1b[m"}},
		{"style ellipsis", NewStyle().Width(5).MaxWidth(5).TruncateEllipsis(true), "hello world", 5, []string{"hel..\x1b[m"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := renderForTest(t, tt.sty, tt.line)
			assertRows(t, got, tt.want...)
			assert.Equal(t, tt.width, MaxLineWidth(got))
		})
	}
}

func TestTruncateToWidth(t *testing.T) {
	t.Parallel()

	runTruncationCases(t, false, []truncationCase{
		{"ascii overflow", "hello world", 5, "hello"},
		{"empty", "", 5, ""},
		{"spaces", "  spaced  ", 4, "  sp"},
		{"ANSI prefix survives without a synthetic reset", "\x1b[38;2;255;0;0mhello\x1b[m", 3, "\x1b[38;2;255;0;0mhel"},
		{"emoji fits", "📁test", 6, "📁test"},
		{"truncate after emoji", "📁test", 5, "📁tes"},
		{"truncate inside emoji", "📁test", 1, ""},
		{"emoji at end fits", "hi📁", 4, "hi📁"},
		{"emoji at end is clipped", "hi📁", 3, "hi"},
		{"multiple emoji fit", "📁📦💻", 6, "📁📦💻"},
		{"multiple emoji clip by whole glyph", "📁📦💻", 4, "📁📦"},
	})
}

func TestTruncateToWidthEllipsis(t *testing.T) {
	t.Parallel()

	runTruncationCases(t, true, []truncationCase{
		{"ascii overflow", "hello world", 8, "hello .."},
		{"ascii fits exactly", "hello", 5, "hello"},
		{"two cells reserved", "abcdef", 4, "ab.."},
		{"short input fits", "hi", 4, "hi"},
		{"empty", "", 5, ""},
		{"ellipsis keeps the ANSI prefix", "\x1b[38;2;255;0;0mhello world\x1b[m", 8, "\x1b[38;2;255;0;0mhello .."},
		{"emoji fits", "📁 FLAKE", 8, "📁 FLAKE"},
		{"emoji truncate with ellipsis", "📁 CONFIGURATION", 8, "📁 CON.."},
		{"emoji too wide for ellipsis", "📁 CONFIGURATION", 2, "📁"},
	})
}

type truncationCase struct {
	name  string
	input string
	width int
	want  string
}

func runTruncationCases(t *testing.T, ellipsis bool, cases []truncationCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := TruncateToWidth([]byte(tt.input), tt.width, ellipsis)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestTruncateToWidthOwnership(t *testing.T) {
	t.Parallel()

	line := []byte("hello")
	fits := TruncateToWidth(line, 10, false)
	clipped := TruncateToWidth(line, 3, false)
	ellipsis := TruncateToWidth(line, 3, true)

	require.Equal(t, "hello", string(fits))
	require.Equal(t, "hel", string(clipped))
	require.Equal(t, "h..", string(ellipsis))
	assert.Same(t, &line[0], &fits[0], "a fitting line is borrowed")
	assert.Same(t, &line[0], &clipped[0], "a plain cut borrows the prefix")
	assert.NotSame(t, &line[0], &ellipsis[0], "ellipsis owns its output")
	assert.Equal(t, "hello", string(line))
}

// TestStylePaddingClampsInsteadOfPanicking proves the renderer is defensive at
// its public boundary: negative and oversized padding values are clamped to the
// pre-rendered space buffer instead of slicing out of bounds.
func TestStylePaddingClampsInsteadOfPanicking(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		style Style
	}{
		{"negative uniform padding", NewStyle().Padding(-5, -5)},
		{"oversized horizontal padding", NewStyle().Padding(0, 5000)},
		{"oversized vertical padding", NewStyle().Padding(5000, 0)},
		{"oversized explicit width", NewStyle().Width(5000).Padding(1, 1)},
		{"oversized single sides", NewStyle().PaddingLeft(5000).PaddingRight(-5).PaddingTop(5000).PaddingBottom(-5)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.NotPanics(t, func() {
				_ = tc.style.RenderLine([]byte("x"))
			})
		})
	}

	assert.Len(t, PaddingBytes(5000), maxPaddingCells, "oversized padding is clamped")
	assert.Empty(t, PaddingBytes(-5), "negative padding is clamped to zero")
}

func TestStyleResetReplay(t *testing.T) {
	t.Parallel()

	const (
		input    = "a\x1b[m\x1b[mb\x1b[0mc\x1b[m"
		replayed = "\x1b[1ma\x1b[m\x1b[1m\x1b[m\x1b[1mb\x1b[0mc\x1b[m\x1b[1m"
		closed   = replayed + "\x1b[m"
	)

	sty := NewStyle().Bold(true)
	line := []byte(input)
	assert.Equal(t, closed, string(sty.RenderLine(line)))
	assert.Equal(t, closed, string(sty.Width(3).RenderLine(line)))

	box := sty.Padding(1, 1).Border(NormalBorder())
	assert.Equal(t, "\x1b[1m┌───┐\x1b[m", string(box.RenderLine([]byte("x\x1b[m"))))

	single := buffer.NewLineBuf()
	sty.AppendStyledLine(single, line)
	assert.Equal(t, closed, single.String())

	out := newTestLines(t)
	sty.RenderLineInto(out, line)
	assertRows(t, out, closed)
	sty.RenderAppend(out, line)
	assertRows(t, out, closed+closed)

	assertRows(t, renderForTest(t, sty, input), replayed)
	assertRows(t, renderForTest(t, sty.Width(3), input), replayed)
}

func TestStyleRenderLineOwnership(t *testing.T) {
	t.Parallel()

	const bold = "\x1b[1m"

	line := []byte("plain")
	plain := NewStyle()
	borrowed := plain.RenderLine(line)
	styled := plain.Bold(true).RenderLine(line)
	padded := plain.Width(6).RenderLine(line)

	require.Equal(t, "plain", string(borrowed))
	require.Equal(t, bold+"plain"+testSGRReset, string(styled))
	require.Equal(t, "plain ", string(padded))
	assert.Same(t, &line[0], &borrowed[0])
	assert.NotSame(t, &line[0], &styled[len(bold)])
	assert.NotSame(t, &line[0], &padded[0])
	assert.Equal(t, "plain", string(line))
}

func renderForTest(t *testing.T, sty Style, rows ...string) *buffer.LinesBuf {
	t.Helper()

	out := newTestLines(t)
	sty.RenderIntoBuf(out, newTestLines(t, rows...))

	return out
}

func newTestLines(t *testing.T, rows ...string) *buffer.LinesBuf {
	t.Helper()

	lines := buffer.NewLinesBuf()
	t.Cleanup(lines.Release)

	for _, row := range rows {
		lines.WriteString(row)
	}

	return lines
}

func assertRows(t *testing.T, got *buffer.LinesBuf, want ...string) {
	t.Helper()

	require.Equal(t, len(want), got.Len(), "row count")

	for i, row := range want {
		assert.Equal(t, row, string(got.Line(i)), "row %d", i)
	}
}
