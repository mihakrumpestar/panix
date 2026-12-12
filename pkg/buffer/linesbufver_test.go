package buffer

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinesBufVerLineBounds(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	assert.Zero(t, buf.Len(), "new buffer should have 0 lines")
	assert.Nil(t, buf.Line(0), "empty buffer has no first line")

	buf.Write([]byte("only"))
	assert.Nil(t, buf.Line(-1), "negative index should return nil")
	assert.Nil(t, buf.Line(1), "index >= Len() should return nil")
}

func TestLinesBufVerWrite(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		lines []string
		batch bool
	}{
		{"Individual", []string{"hello", "world"}, false},
		{"Single", []string{"safe line"}, false},
		{"ANSI", []string{"\x1b[38;2;180;190;254m╰── \x1b[0m\x1b[38;2;166;173;200m⚙\x1b[0m"}, false},
		{"Batch", []string{"a", "bb", "ccc"}, true},
		{"NilBatch", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := NewLinesBufVer()

			if tt.batch {
				var lines [][]byte
				for _, line := range tt.lines {
					lines = append(lines, []byte(line))
				}

				buf.WriteLines(lines)
			} else {
				writeVersionedBytes(buf, tt.lines...)
			}

			assertVersionedLines(t, buf, tt.lines...)
		})
	}
}

func TestLinesBufVerReset(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		before []string
		refill string
		cycles int
	}{
		{"SingleLine", []string{"data"}, "", 1},
		{"Reuse", []string{"line1", "line2"}, "new line", 1},
		{"Repeated", nil, "cycle", 100},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := NewLinesBufVer()
			writeVersionedBytes(buf, tt.before...)

			for cycle := range tt.cycles {
				buf.Reset()
				assert.Zero(t, buf.Len(), "cycle %d: line count after reset", cycle)

				if tt.refill != "" {
					buf.Write([]byte(tt.refill))
					assert.Equal(t, 1, buf.Len(), "cycle %d: refilled line count", cycle)
					assert.Equal(t, tt.refill, string(buf.Line(0)), "cycle %d: refilled content", cycle)
				}
			}
		})
	}
}

func TestLinesBufVerOverrideLastLine(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name         string
		before, want []string
		replace      string
	}{
		{"Grow", []string{"first", "second"}, []string{"first", "replaced"}, "replaced"},
		{"Empty", nil, []string{"only"}, "only"},
		{"Shrink", []string{"a very long line here"}, []string{"short"}, "short"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := NewLinesBufVer()
			writeVersionedBytes(buf, tt.before...)
			buf.OverrideLastLine([]byte(tt.replace))
			assertVersionedLines(t, buf, tt.want...)

			buf.Write([]byte("next"))
			assertVersionedLines(t, buf, append(tt.want, "next")...)
		})
	}
}

func writeVersionedBytes(buf *LinesBufVer, lines ...string) {
	for _, line := range lines {
		buf.Write([]byte(line))
	}
}

func assertVersionedLines(t *testing.T, buf *LinesBufVer, want ...string) {
	t.Helper()

	assert.Equal(t, len(want), buf.Len(), "line count")

	for i, line := range want {
		assert.Equal(t, line, string(buf.Line(i)), "line %d", i)
	}
}

func TestVersionIncrements(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	v0 := buf.Version()

	buf.Write([]byte("line1"))
	assert.NotEqual(t, v0, buf.Version(), "Write should increment version")

	v1 := buf.Version()
	buf.WriteLines([][]byte{[]byte("line2"), []byte("line3")})
	assert.NotEqual(t, v1, buf.Version(), "WriteLines should increment version")

	v2 := buf.Version()
	buf.OverrideLastLine([]byte("replaced"))
	assert.NotEqual(t, v2, buf.Version(), "OverrideLastLine should increment version")

	v3 := buf.Version()
	buf.Reset()
	assert.NotEqual(t, v3, buf.Version(), "Reset should increment version")
}

func TestVersionUnchangedOnRead(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.Write([]byte("data"))
	ver := buf.Version()

	_ = buf.Line(0)
	_ = buf.Len()
	_ = buf.Version()

	assert.Equal(t, ver, buf.Version(), "read operations should not increment version")
}

func TestLinesBufVerJSON(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		lines []string
		wire  string
	}{
		{"HelloWorld", []string{"hello", "world"}, `["hello","world"]`},
		{"AlphaBetaGamma", []string{"alpha", "beta", "gamma"}, `["alpha","beta","gamma"]`},
		{"RoundTrip", []string{"line one", "line two", "line three"}, `["line one","line two","line three"]`},
		{"EmptyClearsStale", nil, `[]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := NewLinesBufVer()
			writeVersionedBytes(buf, tt.lines...)
			data, err := json.Marshal(buf)
			require.NoError(t, err)
			require.Equal(t, tt.wire, string(data))

			restored := NewLinesBufVer()
			if len(tt.lines) == 0 {
				restored.Write([]byte("stale"))
			}

			require.NoError(t, json.Unmarshal(data, restored))
			assertVersionedLines(t, buf, tt.lines...)
			assertVersionedLines(t, restored, tt.lines...)
		})
	}
}

func TestBytesBasic(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	assert.Nil(t, buf.Bytes(), "empty buffer should return nil")

	buf.Write([]byte("hello"))
	buf.Write([]byte("world"))

	assert.Equal(t, "hello\nworld", string(buf.Bytes()))
}

func TestTail(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.SetMaxLines(4)
	buf.WriteString("older")
	buf.WriteString("x")
	buf.WriteString("")
	buf.WriteString("€ transfer")

	expected := [][]byte{[]byte("x"), {}, []byte("\xe2\x82")}
	tail := buf.Tail(3, 2)
	assert.Equal(t, expected, tail)

	buf.OverrideLastLine([]byte("finished"))
	buf.WriteString("next") // Trims the oldest line.

	assert.Equal(t, expected, tail, "writes must not change an earlier tail")
	assert.Equal(t, [][]byte{[]byte("x"), {}, []byte("fi"), []byte("ne")}, buf.Tail(5, 2))
}

func TestStringMethod(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.Write([]byte("alpha"))
	buf.Write([]byte("beta"))

	assert.Equal(t, "alpha\nbeta", buf.String())
}

func TestAppendAndWrite(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.Write([]byte("first"))
	buf.Append([]byte(" +"))
	buf.Append([]byte("more"))
	buf.Write([]byte("second"))

	assert.Equal(t, 2, buf.Len())
	assert.Equal(t, "first +more", string(buf.Line(0)))
	assert.Equal(t, "second", string(buf.Line(1)))
}

func TestAppendStringAndWrite(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.Write([]byte("hello"))
	buf.AppendString(" world")
	buf.Write([]byte("next"))

	assert.Equal(t, 2, buf.Len())
	assert.Equal(t, "hello world", string(buf.Line(0)))
	assert.Equal(t, "next", string(buf.Line(1)))
}

func TestAppendToNewBuffer(t *testing.T) {
	t.Parallel()

	buf := NewLinesBufVer()
	buf.Append([]byte("started"))
	assert.Equal(t, 1, buf.Len())
	assert.Equal(t, "started", string(buf.Line(0)))
}

// --- Trim / maxLines tests ---

func versionedFixture(t *testing.T, limit uint64, lines ...string) *LinesBufVer {
	t.Helper()

	buf := NewLinesBufVer()

	t.Cleanup(func() { buf.inner.Release() })

	if limit != 0 {
		buf.SetMaxLines(limit)
	}

	for _, line := range lines {
		buf.WriteString(line)
	}

	return buf
}

func writeRepeatedLine(buf *LinesBufVer, line string, count int) {
	for range count {
		buf.WriteString(line)
	}
}

func TestSetMaxLinesTrims(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 5)

	for i := range 10 {
		buf.Write([]byte("line" + string(rune('0'+i))))
	}

	assert.Equal(t, 5, buf.Len(), "should be at maxLines after writes")
	assert.Equal(t, uint64(5), buf.LineOffset(), "each write above the limit trims one line")
}

func TestSetMaxLinesBatchTrim(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 100)
	writeRepeatedLine(buf, "line", 101)

	assert.Equal(t, 91, buf.Len(), "should trim a batch of 10 from 101 lines")
	assert.Equal(t, "line", string(buf.Line(0)))
	assert.Equal(t, uint64(10), buf.LineOffset(), "lineOffset should be 10 after first trim")

	snap := buf.Snapshot()
	defer snap.Release()

	assert.Equal(t, buf.LineOffset(), snap.LineOffset(), "snapshot should carry lineOffset")

	writeRepeatedLine(buf, "line", 10)
	assert.Equal(t, uint64(20), buf.LineOffset(), "lineOffset should be 20 after second trim")
	assert.Equal(t, uint64(10), snap.LineOffset(), "later trims must not change the snapshot")
}

func TestNoTrimWhenUnlimited(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 0)
	writeRepeatedLine(buf, "line", 1000)

	assert.Equal(t, 1000, buf.Len(), "unlimited buffer should not trim")
	assert.Zero(t, buf.LineOffset(), "lineOffset should be 0 when no trimming")
}

func TestSnapshotLineOffsetZeroWhenNoTrim(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 0, "hello", "world")

	snap := buf.Snapshot()
	defer snap.Release()

	assert.Zero(t, snap.LineOffset(), "snapshot should have 0 lineOffset when no trimming")
}

func TestIdenticalLinesTrim(t *testing.T) {
	t.Parallel()

	// Simulates the issue scenario: thousands of identical error lines.
	// The buffer should trim correctly regardless of line content.
	const errLine = "'http://localhost:8080/nar/0xabc.nar.zst': HTTP error 200 (OK) (curl error code=18)"

	buf := versionedFixture(t, 100)
	writeRepeatedLine(buf, errLine, 250)

	assert.LessOrEqual(t, buf.Len(), 100, "should not exceed maxLines with identical lines")
	assert.Positive(t, buf.LineOffset(), "should have trimmed some lines")

	// Verify content is correct — all remaining lines should be the error line
	for i := range buf.Len() {
		assert.Equal(t, errLine, string(buf.Line(i)), "line %d should be the error line", i)
	}
}

func TestTrimDoesNotBumpVersionSeparately(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 5, "a", "b", "c", "d", "e", "f")

	// Version should be 6 (6 writes), not 7 (6 writes + 1 trim)
	assert.Equal(t, uint64(6), buf.Version(), "trim should not bump version separately")
}

func TestTailEditsDoNotTrim(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		edit    func(*LinesBufVer)
		wantLen int
	}{
		{"Override", func(buf *LinesBufVer) { buf.OverrideLastLine([]byte("C")) }, 3},
		{"Remove", (*LinesBufVer).RemoveLastLine, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := versionedFixture(t, 3, "a", "b", "c")
			tt.edit(buf)
			assert.Equal(t, tt.wantLen, buf.Len())
			assert.Zero(t, buf.LineOffset(), "no trim should have occurred")
		})
	}
}

func TestTrimOffsetCleared(t *testing.T) {
	t.Parallel()

	buf := versionedFixture(t, 5)
	writeRepeatedLine(buf, "line", 10)

	offset := buf.LineOffset()
	require.Positive(t, offset)

	data, err := json.Marshal(buf)
	require.NoError(t, err)

	restored := NewLinesBufVer()
	require.NoError(t, json.Unmarshal(data, restored))
	assert.Zero(t, restored.LineOffset(), "JSON should not carry lineOffset")
	assert.Equal(t, offset, buf.LineOffset(), "JSON must leave the source offset intact")

	buf.Reset()
	assert.Zero(t, buf.LineOffset(), "Reset should zero lineOffset")
}

func TestLinesBufJoinedWireBytes(t *testing.T) {
	t.Parallel()

	const want = "\nred\x1b[m\n"

	diff := NewLinesBufDiff()
	t.Cleanup(diff.Release)

	ver := versionedFixture(t, 0)
	for _, dst := range []interface {
		WriteString(line string)
		Bytes() []byte
		String() string
	}{diff, ver} {
		assert.Nil(t, dst.Bytes())
		assert.Empty(t, dst.String())

		dst.WriteString("")
		assert.Equal(t, []byte{}, dst.Bytes(), "an empty line is not a nil buffer")
		dst.WriteString("red\x1b[m")
		dst.WriteString("")

		got := dst.Bytes()
		assert.Equal(t, []byte(want), got)
		assert.Equal(t, want, dst.String())

		got[1] = 'x'

		assert.Equal(t, want, dst.String(), "joined output may not alias the source")
	}
}
