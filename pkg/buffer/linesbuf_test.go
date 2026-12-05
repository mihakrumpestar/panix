package buffer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func fixtureLines(t *testing.T, lines ...string) *LinesBuf {
	t.Helper()

	buf := NewLinesBuf()
	t.Cleanup(buf.Release)

	for _, line := range lines {
		buf.WriteString(line)
	}

	return buf
}

func TestTrimFront(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		lines, want []string
		count       int
	}{
		{"Basic", []string{"a", "b", "c", "d", "e"}, []string{"c", "d", "e"}, 2},
		{"OneLine", []string{"first", "second"}, []string{"second"}, 1},
		{"All", []string{"a", "b", "c"}, []string{}, 3},
		{"MoreThanLen", []string{"a", "b"}, []string{}, 10},
		{"Zero", []string{"a", "b"}, []string{"a", "b"}, 0},
		{"Negative", []string{"a"}, []string{"a"}, -1},
		{"Empty", nil, []string{}, 5},
		{"ByteContent", []string{"hello", "world"}, []string{"world"}, 1},
		{"WithANSI", []string{"\x1b[31mred\x1b[0m", "\x1b[32mgreen\x1b[0m", "\x1b[33myellow\x1b[0m"},
			[]string{"\x1b[32mgreen\x1b[0m", "\x1b[33myellow\x1b[0m"}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := fixtureLines(t, tt.lines...)
			buf.TrimFront(tt.count)
			assert.Equal(t, tt.want, linesAsStrings(buf))
			assert.Equal(t, strings.Join(tt.want, ""), string(buf.buf), "bytes must remain compacted")
		})
	}
}

func TestTrimFrontAppendAfter(t *testing.T) {
	t.Parallel()

	buf := fixtureLines(t, "a", "b", "c")

	buf.TrimFront(1)
	buf.WriteString("d")

	assert.Equal(t, []string{"b", "c", "d"}, linesAsStrings(buf))
}

func TestLineOffsetDefault(t *testing.T) {
	t.Parallel()

	buf := fixtureLines(t)
	assert.Zero(t, buf.LineOffset(), "new LinesBuf should have lineOffset 0")
}

func TestCopyFromLineOffset(t *testing.T) {
	t.Parallel()

	src := fixtureLines(t, "data")
	src.lineOffset = 42

	for _, dst := range []interface {
		CopyFrom(src *LinesBuf)
		LineOffset() uint64
	}{fixtureLines(t), versionedFixture(t, 0)} {
		dst.CopyFrom(src)
		assert.Equal(t, uint64(42), dst.LineOffset(), "%T CopyFrom should carry lineOffset", dst)
	}
}

func TestLineOffsetReset(t *testing.T) {
	t.Parallel()

	buf := fixtureLines(t)
	buf.lineOffset = 100
	buf.Reset()

	assert.Zero(t, buf.LineOffset(), "Reset should zero lineOffset")
}

// setLineCase describes one SetLine expectation.
type setLineCase struct {
	name    string
	lines   []string
	index   int
	replace string
	want    []string
}

// runSetLineCases builds a LinesBuf from the case lines, replaces one line and
// asserts the resulting lines.
func TestLinesBufSetLine(t *testing.T) {
	t.Parallel()

	for _, tt := range []setLineCase{
		{
			name:    "replace with equal length",
			lines:   []string{"a", "bb", "ccc"},
			index:   1,
			replace: "xx",
			want:    []string{"a", "xx", "ccc"},
		},
		{
			name:    "replace with longer line",
			lines:   []string{"a", "bb", "ccc"},
			index:   1,
			replace: "four",
			want:    []string{"a", "four", "ccc"},
		},
		{
			name:    "replace with shorter line",
			lines:   []string{"a", "bbbb", "ccc"},
			index:   1,
			replace: "x",
			want:    []string{"a", "x", "ccc"},
		},
		{
			name:    "replace first line",
			lines:   []string{"aa", "bb", "cc"},
			index:   0,
			replace: "zzz",
			want:    []string{"zzz", "bb", "cc"},
		},
		{
			name:    "replace last line",
			lines:   []string{"aa", "bb", "cc"},
			index:   2,
			replace: "z",
			want:    []string{"aa", "bb", "z"},
		},
		{
			name:    "replace with empty line",
			lines:   []string{"aa", "bb", "cc"},
			index:   1,
			replace: "",
			want:    []string{"aa", "", "cc"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := fixtureLines(t, tt.lines...)
			buf.SetLine(tt.index, []byte(tt.replace))
			assert.Equal(t, tt.want, linesAsStrings(buf), "lines after SetLine")
		})
	}
}

func TestLinesBufSetLineCopiesInput(t *testing.T) {
	t.Parallel()

	buf := fixtureLines(t, "aa", "bb")

	line := []byte("XY")
	buf.SetLine(1, line)
	line[0] = 'Z'

	assert.Equal(t, "XY", string(buf.Line(1)), "SetLine must copy the input, not alias it")

	buf.SetLine(0, []byte("QQ"))

	assert.Equal(t, "QQ", string(buf.Line(0)))
	assert.Equal(t, "XY", string(buf.Line(1)), "other lines must stay intact")
}

func TestLinesBufSetLineOutOfBoundsPanics(t *testing.T) {
	t.Parallel()

	buf := fixtureLines(t, "aa")

	assert.Panics(t, func() { buf.SetLine(1, []byte("x")) }, "out of range must panic like Line")
	assert.Panics(t, func() { buf.SetLine(-1, []byte("x")) }, "negative index must panic like Line")
}

func TestLinesBufDiffSetLine(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufDiff()
	buf.WriteString("aa")

	buf.SetLine(5, []byte("x"))
	buf.SetLine(-1, []byte("x"))

	assert.Equal(t, []string{"aa"}, linesAsStrings(buf.LinesBuf), "out of bounds must be a no-op")

	buf.SetLine(0, []byte("bb"))

	assert.Equal(t, []string{"bb"}, linesAsStrings(buf.LinesBuf), "in bounds must replace")
}

// linesAsStrings returns all lines of buf as strings.
func linesAsStrings(buf *LinesBuf) []string {
	out := make([]string, buf.Len())

	for i := range buf.Len() {
		out[i] = string(buf.Line(i))
	}

	return out
}

func TestLinesBufBulkCopyOffsets(t *testing.T) {
	t.Parallel()

	// Force offset growth and check copying a slice starting at a nonzero offset.
	dst := &LinesBuf{indexes: make([]int, 0, 1), lineOffset: 4, maxLines: 5}
	dst.WriteString("before")

	src := fixtureLines(t, "", "xyz")
	src.lineOffset = 10
	dst.AppendFrom(src)
	dst.AppendFrom(nil)
	dst.WritePaddedView([]byte("skipABCxyend"), []int{0, 4, 7, 7, 9, 12}, 1, 4)
	dst.WritePaddedView([]byte("skip"), []int{0, 4}, 1, 1)

	assert.Equal(t, []string{"before", "", "xyz", "ABC", "", "xy"}, linesAsStrings(dst))
	assert.Equal(t, []int{0, 6, 6, 9, 12, 12}, dst.indexes)
	assert.Equal(t, uint64(4), dst.LineOffset())
	assert.Equal(t, uint64(5), dst.MaxLines())
}
