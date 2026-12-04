package zeroterm

import (
	"fmt"
	"os"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const frameTestHeight = 120

// TestShrinkThenGrowWithIdenticalPrefix exercises the program's real frame
// history. On shrink, even identical rows must be rewritten to avoid stale
// terminal content; on growth, changed and newly exposed rows must be drawn.
//
//nolint:paralleltest // package-level globals not concurrency-safe
func TestShrinkThenGrowWithIdenticalPrefix(t *testing.T) {
	full := toLinesBuffer(
		"=== Header ===", "", "=== Stats Table ===", "", "row1 | data1",
		"row2 | data2", "", "=== Phase Status ===", "", "INSPECT  BUILD  DONE",
		"   1      2      3", "", "=== Build Logs ===", "", "flake1 (5.23s)",
		"  machine (2.50s)", "===",
	)
	short := toLinesBuffer(
		"=== Header ===", "", "=== Stats Table ===", "", "", "", "",
		"=== Build Logs ===", "", "", "", "", "=== Build Logs ===", "",
	)

	model := &frameTestModel{}
	prog := NewProgram(model)
	output, err := os.CreateTemp(t.TempDir(), "frame")
	require.NoError(t, err)
	t.Cleanup(func() { _ = output.Close() })

	prog.terminal = &Terminal{out: output}
	prog.height = frameTestHeight

	var offset int

	render := func(frame *buffer.LinesBufDiff) string {
		t.Helper()

		model.frame = frame

		prog.renderFrame()

		data, readErr := os.ReadFile(output.Name())
		require.NoError(t, readErr)

		written := string(data[offset:])
		offset = len(data)

		return written
	}

	render(full)

	shrink := render(short)
	for i := range short.Len() {
		assert.Contains(t, shrink, frameRow(i, short), "short frame row %d", i)
	}

	for i := short.Len(); i < full.Len(); i++ {
		assert.NotContains(t, shrink, frameRow(i, full), "stale full frame row %d", i)
	}

	assert.Contains(t, shrink, fmt.Sprintf("\x1b[%d;1H\x1b[J", short.Len()+1))

	grow := render(full)
	for i := range full.Len() {
		if i >= short.Len() || string(full.Line(i)) != string(short.Line(i)) {
			assert.Contains(t, grow, frameRow(i, full), "grown frame row %d", i)
		}
	}
}

type frameTestModel struct {
	dummyModel

	frame *buffer.LinesBufDiff
}

func (m *frameTestModel) Render(dst *buffer.LinesBufDiff, _ uint64) {
	for i := range m.frame.Len() {
		dst.Write(m.frame.Line(i))
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestShrinkThenGrow(t *testing.T) {
	full := toLinesBuffer(
		"F-000", "F-001", "F-002", "F-003", "F-004",
		"F-005", "F-006", "F-007", "F-008", "F-009",
		"F-010", "F-011", "F-012", "F-013", "F-014",
		"F-015", "F-016", "F-017",
	)
	short := toLinesBuffer("S-000", "S-001", "S-002", "S-003", "S-004", "S-005", "S-006", "S-007", "S-008")
	shrink, grow := renderLineTransition(full, short)

	for i := short.Len(); i < full.Len(); i++ {
		assert.NotContains(t, shrink, string(full.Line(i)), "stale full frame row %d", i)
	}

	for i := range full.Len() {
		assert.Contains(t, grow, frameRow(i, full), "grown frame row %d", i)
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestRenderFrameWithANSIContent(t *testing.T) {
	full := toLinesBuffer(
		"\x1b[1;34m=== HEADER ===\x1b[0m",
		"",
		"\x1b[1m=== Stats Table ===\x1b[0m",
		"",
		"\x1b[1m\x1b[2m\x1b[3m\x1b[4m\x1b[5m\x1b[6m\x1b[7m\x1b[8m\x1b[9m\x1b[10m\x1b[11m\x1b[12m",
		"row 1 | value \x1b[31mERROR\x1b[0m",
		"",
		"\x1b[1m=== Phase Status ===\x1b[0m",
		"",
		"INSPECT  BUILD  TRANSFER  ACTIVATE  DONE",
		"   1       2       1         2        3",
		"",
		"\x1b[1m=== Build Logs ===\x1b[0m",
		"",
		"\x1b[33mflake\x1b[0m (5.23s)",
		"  \x1b[32mconfig\x1b[0m",
		"    \x1b[34mmachine\x1b[0m (2.50s)",
		"      INSPECT  (0.50s)",
		"        1 check (0.50s)",
		"===",
	)
	short := toLinesBuffer(
		"\x1b[1;34m=== HEADER ===\x1b[0m", "", "\x1b[1m=== Stats Table ===\x1b[0m",
		"", "", "\x1b[1m=== Build Logs ===\x1b[0m", "", "", "===",
	)
	shrink, grow := renderLineTransition(full, short)
	assert.Contains(t, shrink, frameRow(5, short), "changed build logs header missing")
	assert.Contains(t, shrink, frameRow(8, short), "changed footer missing")

	for i := short.Len(); i < full.Len(); i++ {
		assert.NotContains(t, shrink, frameRow(i, full), "stale ANSI frame row %d", i)
	}

	for i := range full.Len() {
		line := string(full.Line(i))
		if line != "" && (i > 4 || line != string(short.Line(i))) {
			assert.Contains(t, grow, line, "grown ANSI frame row %d", i)
		}
	}
}

// renderLineTransition drives RenderLines directly, with no Program redraw.
func renderLineTransition(full, short *buffer.LinesBufDiff) (string, string) {
	prev := buffer.NewLinesBufDiff()
	out := RenderLines(nil, full.Diff(prev), full, 0, frameTestHeight)
	// Diff updates prev, so retain the pre-diff row count for RenderLines.
	prevCount := prev.Len()
	out = RenderLines(out[:0], short.Diff(prev), short, prevCount, frameTestHeight)
	shrink := string(out)
	prevCount = prev.Len()
	out = RenderLines(out[:0], full.Diff(prev), full, prevCount, frameTestHeight)

	return shrink, string(out)
}

func frameRow(index int, frame *buffer.LinesBufDiff) string {
	return fmt.Sprintf("\x1b[%d;1H%s", index+1, frame.Line(index))
}

// TestAppendSanitizedLine verifies that only text and SGR are written. Zone
// markers must never reach the physical terminal (GH issue #31): strict
// terminal parsers may print malformed or unknown CSI as literal text.
//
// Any digits-terminated CSI (\x1b[<digits>z, \x1b[<digits>/z) is
// stripped deliberately: no standard terminal command uses a pure
// digit parameter list with final 'z', so the only realistic sources
// are panix's own markers.
func TestAppendSanitizedLine(t *testing.T) {
	t.Parallel()

	id := zoneIDFromDigits([]byte("1341689252"))
	open := string(id.FormatOpen(nil))
	closeMarker := string(id.FormatClose(nil))

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text passthrough", "hello world", "hello world"},
		{"strips carriage returns", "ab\rcd", "abcd"},
		{"strips open and close markers", open + "hello" + closeMarker, "hello"},
		{"strips nested markers", open + open + "xy" + closeMarker + closeMarker, "xy"},
		{"marker and CR mixed", open + "a\rb" + closeMarker, "ab"},
		{"preserves SGR", "\x1b[31mred\x1b[0m", "\x1b[31mred\x1b[0m"},
		{"preserves non-zone SGR", "\x1b[38;2;1;2;3m", "\x1b[38;2;1;2;3m"},
		{"strips truncated CSI", "\x1b[123", ""},
		// The legacy (pre-fix) close form is not a valid marker; the
		// final frame guard strips it as a non-SGR CSI.
		{"strips legacy close form", "\x1b[/42z", ""},
		// Deliberate drop: digits-z CSI is not a standard command, and
		// strict parsers would print it as text.
		{"strips foreign digits-z CSI", "x\x1b[999zy", "xy"},
		{"strips foreign digits-slash-z CSI", "x\x1b[999/zy", "xy"},
		{"strips OSC 52", "a\x1b]52;c;c2VjcmV0\x07b", "ab"},
		{"strips OSC 8", "a\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\b", "alinkb"},
		{"strips DCS", "a\x1bPpayload\x1b\\b", "ab"},
		{"strips cursor and erase CSI", "a\x1b[2J\x1b[1;1H\x1b[Kb", "ab"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, string(appendSanitizedLine(nil, []byte(tt.in))), "input %q", tt.in)
	}
}

// TestRenderLinesStripsZoneMarkers is the regression test for GH issue
// #31: zone hit-test markers leaked verbatim into terminal output, and
// the x/ansi parser (as embedded by tuios) printed the malformed close
// marker \x1b[/<id>z as literal digits, garbling the layout.
func TestRenderLinesStripsZoneMarkers(t *testing.T) {
	t.Parallel()

	id := zoneIDFromDigits([]byte("1341689252"))

	src := buffer.NewLinesBuf()
	defer src.Release()

	id.MarkBuf([]byte("hello world"), src)

	frame := buffer.NewLinesBufDiff()
	frame.Write(src.Line(0))

	diffs := frame.Diff(buffer.NewLinesBufDiff())
	out := string(RenderLines(nil, diffs, frame, 0, 10))

	assert.Contains(t, out, "\x1b[1;1Hhello world", "content must be rendered: %q", out)
	assert.NotContains(t, out, "1341689252", "zone ID digits must never leak: %q", out)
	assert.NotContains(t, out, string(id.FormatOpen(nil)), "open marker must never leak: %q", out)
	assert.NotContains(t, out, string(id.FormatClose(nil)), "close marker must never leak: %q", out)
}

// TestDiffLinesSameLengthDifferentContent ensures that when frames have
// the same length but different content on every line, all lines are in diffs.
//
//nolint:paralleltest // package-level globals not concurrency-safe
func TestDiffLinesSameLengthDifferentContent(t *testing.T) {
	a := toLinesBuffer("A", "B", "C", "D", "E")
	b := toLinesBuffer("X", "Y", "Z", "W", "V")

	diffs := b.Diff(a)
	assert.Len(t, diffs, 5)
}

// TestDiffLinesPartialIdentical ensures lines that are identical are not in diffs.
//
//nolint:paralleltest // package-level globals not concurrency-safe
func TestDiffLinesPartialIdentical(t *testing.T) {
	a := toLinesBuffer("A", "B", "C", "D", "E")
	b := toLinesBuffer("A", "Y", "C", "W", "E")

	diffs := b.Diff(a)
	assert.Len(t, diffs, 2)

	for _, d := range diffs {
		assert.True(t, d == 1 || d == 3, "unexpected diff at line %d", d)
	}
}

func toLinesBuffer(lines ...string) *buffer.LinesBufDiff {
	buf := buffer.NewLinesBufDiff()
	for _, line := range lines {
		buf.Write([]byte(line))
	}

	return buf
}
