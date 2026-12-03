package style

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
)

func strsToLineBufs(strs ...string) []*buffer.LinesBuf {
	blocks := make([]*buffer.LinesBuf, len(strs))
	for idx, text := range strs {
		block := buffer.NewLinesBuf(len(text))
		for line := range strings.SplitSeq(text, "\n") {
			block.WriteString(line)
		}

		blocks[idx] = block
	}

	return blocks
}

func releaseLineBufs(bufs []*buffer.LinesBuf) {
	for _, lb := range bufs {
		lb.Release()
	}
}

func TestJoinHorizontalBufs_Equivalence(t *testing.T) {
	t.Parallel()

	sty := NewStyle().Foreground(Color("#8BE9FD"))
	ansiStr := func(text string) string {
		return string(sty.RenderLine([]byte(text)))
	}

	cases := []struct {
		name string
		pos  Position
		strs []string
	}{
		{"Top_SingleLines", Top, []string{"📋 ", "BUILD", " (1.23s)"}},
		{"Top_DiffHeight", Top, []string{"📋 \n   ", "flake1\nflake2\nflake3", " (1.23s)"}},
		{"Top_WithANSI", Top, []string{ansiStr("📋 "), ansiStr("flake1\nflake2\nflake3"), ansiStr(" (1.23s)")}},
		{"Center_DiffHeight", Center, []string{"📋 ", "line1\nline2\nline3", " (1.23s)"}},
		{"Bottom_DiffHeight", Bottom, []string{"📋 ", "line1\nline2\nline3", " (1.23s)"}},
		{"SingleString", Top, []string{"hello"}},
		{"Empty", Top, []string{}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var lgPos lipgloss.Position

			switch testCase.pos {
			case Top:
				lgPos = lipgloss.Top
			case Center:
				lgPos = lipgloss.Center
			case Bottom:
				lgPos = lipgloss.Bottom
			}

			expected := lipgloss.JoinHorizontal(lgPos, testCase.strs...)

			blocks := strsToLineBufs(testCase.strs...)
			defer releaseLineBufs(blocks)

			buf := buffer.NewLinesBuf()
			JoinHorizontalBufs(buf, testCase.pos, blocks...)
			got := buffer.LinesBufToStringForTests(buf)
			buf.Release()

			assert.Equal(t, expected, got, "Mismatch for %s", testCase.name)
		})
	}
}

func TestJoinHorizontalBufs_EmptyBlocks(t *testing.T) {
	t.Parallel()

	buf := buffer.NewLinesBuf()
	JoinHorizontalBufs(buf, Top)

	assert.Equal(t, 0, buf.Len())
	buf.Release()

	single := buffer.NewLinesBuf()
	single.WriteLine([]byte("hello"))

	buf = buffer.NewLinesBuf()
	JoinHorizontalBufs(buf, Top, single)

	assert.Equal(t, 1, buf.Len())
	assert.Equal(t, "hello", string(buf.Line(0)))
	buf.Release()
	single.Release()
}
