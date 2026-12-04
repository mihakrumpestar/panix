package style

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
)

func bytesJoinLines(lines [][]byte) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = string(l)
	}

	return strings.Join(parts, "\n")
}

func TestNewStyle_ZeroValue(t *testing.T) {
	t.Parallel()

	sty := NewStyle()

	assert.False(t, sty.bold || sty.hasBorder || sty.width != 0 || sty.maxWidth != 0, "NewStyle() should produce zero-value style")
	assert.Empty(t, sty.fgPrefix, "NewStyle() should have no color prefixes")
	assert.Empty(t, sty.bgPrefix, "NewStyle() should have no color prefixes")
}

func TestStyle_ChainMethodsReturnCopy(t *testing.T) {
	t.Parallel()

	original := NewStyle()
	modified := original.Bold(true)

	assert.False(t, original.bold, "Bold(true) mutated original style; methods must return copies")
	assert.True(t, modified.bold, "Bold(true) did not set bold on returned copy")
}

func TestStyle_ForegroundAndBackground(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Foreground(Color("#FF0000")).Background(Color("#00FF00"))

	assert.Equal(t, []byte("\x1b[38;2;255;0;0m"), sty.fgPrefix, "Foreground prefix")
	assert.Equal(t, []byte("\x1b[48;2;0;255;0m"), sty.bgPrefix, "Background prefix")
}

func TestStyle_Width(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(20)

	assert.Equal(t, 20, sty.width)
}

func TestStyle_MaxWidth(t *testing.T) {
	t.Parallel()

	sty := NewStyle().MaxWidth(40)

	assert.Equal(t, 40, sty.maxWidth)
}

func TestStyle_Align(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Align(Center)

	assert.InDelta(t, float64(Center), float64(sty.align), 0.01)
}

func TestStyle_Padding(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Padding(2, 3)

	assert.Equal(t, 2, sty.padTop)
	assert.Equal(t, 2, sty.padBottom)
	assert.Equal(t, 3, sty.padLeft)
	assert.Equal(t, 3, sty.padRight)
}

func TestStyle_PaddingIndividual(t *testing.T) {
	t.Parallel()

	sty := NewStyle().PaddingTop(1).PaddingRight(2).PaddingBottom(3).PaddingLeft(4)

	assert.Equal(t, 1, sty.padTop)
	assert.Equal(t, 2, sty.padRight)
	assert.Equal(t, 3, sty.padBottom)
	assert.Equal(t, 4, sty.padLeft)
}

func TestStyle_Border_AllSides(t *testing.T) {
	t.Parallel()

	b := NormalBorder()
	sty := NewStyle().Border(b)

	assert.True(t, sty.hasBorder && sty.borderTop && sty.borderRight && sty.borderBottom && sty.borderLeft,
		"Border(b) with no sides should enable all four sides")
}

func TestStyle_Border_SelectiveSides(t *testing.T) {
	t.Parallel()

	b := NormalBorder()
	sty := NewStyle().Border(b, true, false, true, false)

	assert.True(t, sty.borderTop && !sty.borderRight && sty.borderBottom && !sty.borderLeft,
		"Border(b, true, false, true, false) should set top+bottom only")
}

func TestStyle_GetForegroundGetBackground(t *testing.T) {
	t.Parallel()

	c := Color("#FF0000")
	sty := NewStyle().Foreground(c).Background(c)

	assert.NotEmpty(t, sty.GetForeground())
	assert.NotEmpty(t, sty.GetBackground())
}

func TestStyle_Bytes(t *testing.T) {
	t.Parallel()

	assert.Empty(t, NewStyle().Bytes(), "NewStyle().Bytes() should be empty")

	got := NewStyle().Foreground(Color("#FF0000")).Bytes()
	assert.True(t, bytes.Contains(got, []byte("\x1b[38;2;255;0;0m")), "missing fg prefix")
	assert.True(t, bytes.Contains(got, ansiReset), "missing reset")

	got = NewStyle().Bold(true).Bytes()
	assert.True(t, bytes.Contains(got, ansiBold), "missing bold")
	assert.True(t, bytes.Contains(got, ansiReset), "missing reset")

	got = NewStyle().Faint(true).Bytes()
	assert.True(t, bytes.Contains(got, ansiFaint), "missing faint")
	assert.True(t, bytes.Contains(got, ansiReset), "missing reset")
}

func TestStyle_Faint(t *testing.T) {
	t.Parallel()

	original := NewStyle()
	modified := original.Faint(true)

	assert.False(t, original.faint, "Faint(true) mutated original style")
	assert.True(t, modified.faint, "Faint(true) did not set faint on returned copy")
}

func TestStyle_Render_Faint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sty  Style
		line string
		want string
	}{
		{
			name: "faint wraps the line",
			sty:  NewStyle().Faint(true),
			line: "dim me",
			want: "\x1b[2mdim me\x1b[m",
		},
		{
			name: "faint re-emits after an embedded reset",
			sty:  NewStyle().Faint(true),
			line: "a\x1b[mb",
			want: "\x1b[2ma\x1b[m\x1b[2mb\x1b[m",
		},
		{
			name: "faint combines with foreground",
			sty:  NewStyle().Faint(true).Foreground(Color("#FF0000")),
			line: "x",
			want: "\x1b[38;2;255;0;0m\x1b[2mx\x1b[m",
		},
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

func TestStyle_Render_Empty(t *testing.T) {
	t.Parallel()

	assert.Nil(t, renderForTest(NewStyle()))
}

func TestStyle_Render_NoFormatting(t *testing.T) {
	t.Parallel()

	got := renderForTest(NewStyle(), "hello")
	assert.Len(t, got, 1)
	assert.Equal(t, "hello", string(got[0]))
}

func TestStyle_Render_ForegroundOnly(t *testing.T) {
	t.Parallel()

	got := renderForTest(NewStyle().Foreground(Color("#8BE9FD")), "hello")
	visible := StripANSI(got[0])

	assert.Equal(t, "hello", string(visible))
	assert.True(t, bytes.Contains(got[0], []byte("\x1b[")))
}

func TestStyle_Render_MultiLineColor(t *testing.T) {
	t.Parallel()

	got := renderForTest(NewStyle().Foreground(Color("#8BE9FD")), "line1\nline2")
	for lineIdx, line := range got {
		assert.True(t, bytes.Contains(line, []byte("\x1b[38;2;")), "Line %d missing fg prefix", lineIdx)
	}
}

func TestStyle_Render_WithBorder(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).Border(NormalBorder())
	got := renderForTest(sty, "hi")

	gotStr := bytesJoinLines(got)
	assert.Contains(t, gotStr, "┌")
	assert.Contains(t, gotStr, "└")

	visible := StripANSI([]byte(gotStr))
	assert.True(t, bytes.Contains(visible, []byte("│")))
}

func TestStyle_Render_BorderTopOnly(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).Border(NormalBorder(), true, false, false, false)
	got := renderForTest(sty, "hi")
	gotStr := bytesJoinLines(got)

	assert.Contains(t, gotStr, "┌", "Missing top-left corner")
	assert.NotContains(t, gotStr, "└", "Should not contain bottom-left corner")
}

func TestStyle_Render_PaddingHorizontal(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(10).Padding(0, 2)
	got := renderForTest(sty, "hi")
	visible := StripANSI(got[0])

	assert.Equal(t, "hi", strings.TrimSpace(string(visible)))
}

func TestStyle_Render_PaddingVertical(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).PaddingTop(1).PaddingBottom(1)
	got := renderForTest(sty, "hi")

	assert.GreaterOrEqual(t, len(got), 3, "Expected 3+ lines")
}

func TestStyle_Render_Alignment(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		pos  Position
		want string
	}{
		{"Left", Left, "hi        "},
		{"Center", Center, "    hi    "},
		{"Right", Right, "        hi"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := renderForTest(NewStyle().Width(10).Align(tt.pos), "hi")
			assert.Equal(t, tt.want, string(StripANSI(got[0])))
		})
	}
}

func TestStyle_Render_MaxWidth_Truncate(t *testing.T) {
	t.Parallel()

	sty := NewStyle().MaxWidth(5)
	got := renderForTest(sty, "hello world")
	visible := StripANSI(got[0])

	assert.LessOrEqual(t, CellWidth(visible), 5)
}

func TestStyle_BorderForeground(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).Border(NormalBorder()).BorderForeground(Color("#FF0000"))
	got := renderForTest(sty, "hi")
	gotStr := bytesJoinLines(got)

	assert.Contains(t, gotStr, "\x1b[38;2;255;0;0m")
}

func TestStyle_BorderSideForeground(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).Border(NormalBorder()).
		BorderTopForeground(Color("#FF0000")).
		BorderRightForeground(Color("#00FF00")).
		BorderBottomForeground(Color("#0000FF")).
		BorderLeftForeground(Color("#FFFF00"))
	got := renderForTest(sty, "hi")
	gotStr := bytesJoinLines(got)

	for _, prefix := range []string{
		"\x1b[38;2;255;0;0m",
		"\x1b[38;2;0;255;0m",
		"\x1b[38;2;0;0;255m",
		"\x1b[38;2;255;255;0m",
	} {
		assert.Contains(t, gotStr, prefix, "Border side color %q not found", prefix)
	}
}

func TestTruncateToWidth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		maxW  int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello", 3, "hel"},
		{"hello world", 5, "hello"},
		{"", 5, ""},
		{"  spaced  ", 4, "  sp"},
	}

	for _, testCase := range cases {
		got := truncateToWidth([]byte(testCase.input), testCase.maxW, false)
		assert.Equal(t, testCase.want, string(got), "truncateToWidth(%q, %d)", testCase.input, testCase.maxW)
	}
}

func TestTruncateToWidth_WithANSI(t *testing.T) {
	t.Parallel()

	colored := []byte("\x1b[38;2;255;0;0mhello\x1b[m")
	got := truncateToWidth(colored, 3, false)
	visible := StripANSI(got)

	assert.Equal(t, "hel", string(visible))
}

func TestTruncateToWidth_Emoji(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		maxW  int
		want  string
	}{
		{"emoji fits", "📁test", 6, "📁test"},
		{"truncate after emoji", "📁test", 5, "📁tes"},
		{"truncate inside emoji", "📁test", 1, ""},
		{"emoji at end", "hi📁", 4, "hi📁"},
		{"emoji at end truncate", "hi📁", 3, "hi"},
		{"multiple emoji", "📁📦💻", 6, "📁📦💻"},
		{"multiple emoji truncate", "📁📦💻", 4, "📁📦"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := truncateToWidth([]byte(testCase.input), testCase.maxW, false)
			assert.Equal(t, testCase.want, string(got))
		})
	}
}

func TestTruncateToWidth_EmojiEllipsis(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		maxW  int
		want  string
	}{
		{"emoji fits", "📁 FLAKE", 8, "📁 FLAKE"},
		{"emoji truncate with ellipsis", "📁 CONFIGURATION", 8, "📁 CON.."},
		{"emoji too wide for ellipsis", "📁 CONFIGURATION", 2, "📁"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := truncateToWidth([]byte(testCase.input), testCase.maxW, true)
			assert.Equal(t, testCase.want, string(got))
		})
	}
}

func TestTruncateToWidth_Ellipsis(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		maxW  int
		want  string
	}{
		{"hello world", 8, "hello .."},
		{"hello", 5, "hello"},
		{"hello", 3, "h.."},
		{"abcdef", 4, "ab.."},
		{"hi", 4, "hi"},
		{"", 5, ""},
	}

	for _, testCase := range cases {
		got := truncateToWidth([]byte(testCase.input), testCase.maxW, true)
		assert.Equal(t, testCase.want, string(got))
	}
}

func TestTruncateToWidth_EllipsisWithANSI(t *testing.T) {
	t.Parallel()

	colored := []byte("\x1b[38;2;255;0;0mhello world\x1b[m")
	got := truncateToWidth(colored, 8, true)
	visible := StripANSI(got)

	assert.Equal(t, "hello ..", string(visible))
}

func TestStyle_TruncateEllipsis(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(5).MaxWidth(5).TruncateEllipsis(true)
	got := renderForTest(sty, "hello world")
	visible := StripANSI(got[0])

	assert.Equal(t, "hel..", string(visible))
}

func maxLineWidthBytes(lines [][]byte) int {
	maxW := 0
	for _, line := range lines {
		if w := CellWidth(line); w > maxW {
			maxW = w
		}
	}

	return maxW
}

func TestWidthWithMaxWidth(t *testing.T) {
	t.Parallel()

	const longText = "hello world and more"

	wide := NewStyle().Width(20).MaxWidth(10)

	for _, tt := range []struct {
		name string
		sty  Style
		line string
	}{
		{"ContentClipped", wide, longText},
		{"ShortContentNotOverPadded", wide.Width(30), "hi"},
		{"WithBorder", wide.Border(RoundedBorder()), longText},
		{"WithPadding", wide.Padding(0, 1), longText},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.LessOrEqual(t, maxLineWidthBytes(renderForTest(tt.sty, tt.line)), 10)
		})
	}
}

func TestWidthWithMaxWidth_EqualValues(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Width(10).MaxWidth(10)
	got := renderForTest(sty, "hi")

	assert.Equal(t, 10, maxLineWidthBytes(got))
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

	single := buffer.NewLineBuf()
	sty.AppendStyledLine(single, line)
	assert.Equal(t, closed, single.String())

	out := buffer.NewLinesBuf()
	t.Cleanup(out.Release)
	sty.RenderLineInto(out, line)
	assert.Equal(t, closed, string(out.Line(0)))
	sty.RenderAppend(out, line)
	assert.Equal(t, closed+closed, string(out.Line(0)))

	assert.Equal(t, []byte(replayed), renderForTest(sty, input)[0])
	assert.Equal(t, []byte(replayed), renderForTest(sty.Width(3), input)[0])
}

func TestStyleRenderPlainLineBorrowsInput(t *testing.T) {
	t.Parallel()

	line := []byte("plain")
	got := NewStyle().RenderLine(line)
	assert.Same(t, &line[0], &got[0])
}

func renderForTest(sty Style, content ...string) [][]byte {
	if content == nil && !sty.hasBorder && sty.padTop == 0 && sty.padBottom == 0 && sty.width == 0 {
		return nil
	}

	contentBuf := buffer.NewLinesBuf()
	defer contentBuf.Release()

	for _, line := range content {
		contentBuf.WriteString(line)
	}

	resultBuf := buffer.NewLinesBuf()
	defer resultBuf.Release()

	sty.RenderIntoBuf(resultBuf, contentBuf)

	result := resultBuf.Lines()

	resultCopy := make([][]byte, len(result))
	for i, line := range result {
		resultCopy[i] = bytes.Clone(line)
	}

	return resultCopy
}
