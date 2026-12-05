package style

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
)

func TestAnsiStyle_Equivalence(t *testing.T) {
	t.Parallel()

	colors := []string{"#F1FA8C", "#50FA7B", "#FF5555", "#8BE9FD"}
	bolds := []bool{false, true}

	tests := []string{
		"hello",
		"line1\nline2\nline3",
		"emoji 📦 here",
		"📁 flake1",
		"long line: " + strings.Repeat("x", 200),
	}

	for _, color := range colors {
		for _, bold := range bolds {
			lgSty := lipgloss.NewStyle().Foreground(lipgloss.Color(color))
			if bold {
				lgSty = lgSty.Bold(true)
			}

			sty := NewStyle().Foreground(Color(color))
			if bold {
				sty = sty.Bold(true)
			}

			for _, input := range tests {
				expected := lgSty.Render(input)
				src := testTextBuf(input)

				buf := buffer.NewLinesBuf()
				sty.RenderIntoBuf(buf, src)
				got := buffer.LinesBufToStringForTests(buf)

				expectedVisible := string(StripANSI([]byte(expected)))
				gotVisible := string(StripANSI([]byte(got)))

				assert.Equal(t, expectedVisible, gotVisible,
					"Visible content mismatch for %q (color=%s bold=%v)", input, color, bold)

				if input != "" {
					assert.Contains(t, got, "\x1b[",
						"Missing ANSI sequences for %q (color=%s bold=%v)", input, color, bold)
				}

				buf.Release()
				src.Release()
			}
		}
	}
}

func TestAnsiStyle_EmptyString(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Foreground(Color("#F1FA8C"))

	buf := buffer.NewLinesBuf()
	sty.RenderIntoBuf(buf, nil)

	assert.Equal(t, 0, buf.Len())

	buf.Release()
}

func testTextBuf(text string) *buffer.LinesBuf {
	out := buffer.NewLinesBuf()
	for line := range strings.SplitSeq(text, "\n") {
		out.WriteString(line)
	}

	return out
}
