package style

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	benchPlainLine          = "hello world"
	benchWidthANSI          = "\x1b[38;2;255;121;198m📋BUILD\x1b[m"
	benchWidthEmoji         = "📁 📦 💻 📋 ⚙ ✗"
	benchWidthCommandNumber = "1 "
	benchHeightMultiLine    = "line1\nline2\nline3\nline4\nline5"
	benchHeightLongLines    = 100
)

func Benchmark__Width_ASCII(b *testing.B) {
	input := benchPlainLine

	// This case includes the string-to-byte conversion in the timed loop.
	for b.Loop() {
		_ = CellWidth([]byte(input))
	}
}

func Benchmark_Lipgloss__Width_ASCII(b *testing.B) {
	benchmarkLipglossWidth(b, benchPlainLine)
}

func Benchmark__Width_WithANSI(b *testing.B) {
	benchmarkCellWidth(b, []byte(benchWidthANSI))
}

func Benchmark_Lipgloss__Width_WithANSI(b *testing.B) {
	benchmarkLipglossWidth(b, benchWidthANSI)
}

func Benchmark__Width_Emoji(b *testing.B) {
	benchmarkCellWidth(b, []byte(benchWidthEmoji))
}

func Benchmark_Lipgloss__Width_Emoji(b *testing.B) {
	benchmarkLipglossWidth(b, benchWidthEmoji)
}

func Benchmark__Width_CommandNumber(b *testing.B) {
	benchmarkCellWidth(b, []byte(benchWidthCommandNumber))
}

func Benchmark_Lipgloss__Width_CommandNumber(b *testing.B) {
	benchmarkLipglossWidth(b, benchWidthCommandNumber)
}

func Benchmark__Height_SingleLine(b *testing.B) {
	benchmarkCountLines(b, benchPlainLine)
}

func Benchmark_Lipgloss__Height_SingleLine(b *testing.B) {
	benchmarkLipglossHeight(b, benchPlainLine)
}

func Benchmark__Height_MultiLine(b *testing.B) {
	benchmarkCountLines(b, benchHeightMultiLine)
}

func Benchmark_Lipgloss__Height_MultiLine(b *testing.B) {
	benchmarkLipglossHeight(b, benchHeightMultiLine)
}

func Benchmark__Height_LongMultiLine(b *testing.B) {
	benchmarkCountLines(b, heightBenchLongInput())
}

func Benchmark_Lipgloss__Height_LongMultiLine(b *testing.B) {
	benchmarkLipglossHeight(b, heightBenchLongInput())
}

func benchmarkCellWidth(b *testing.B, input []byte) {
	b.Helper()

	for b.Loop() {
		_ = CellWidth(input)
	}
}

func benchmarkLipglossWidth(b *testing.B, input string) {
	b.Helper()

	for b.Loop() {
		_ = lipgloss.Width(input)
	}
}

func benchmarkCountLines(b *testing.B, input string) {
	b.Helper()

	for b.Loop() {
		_ = CountLines(input)
	}
}

func benchmarkLipglossHeight(b *testing.B, input string) {
	b.Helper()

	for b.Loop() {
		_ = lipgloss.Height(input)
	}
}

func heightBenchLongInput() string {
	var builder strings.Builder

	for idx := range benchHeightLongLines {
		if idx > 0 {
			builder.WriteByte('\n')
		}

		builder.WriteString("line " + strconv.Itoa(idx))
	}

	return builder.String()
}

// --- Horizontal join ---

func Benchmark__JoinHorizontal(b *testing.B) {
	benchmarkJoinHorizontal(b, "\x1b[1;34msrc/\x1b[0m \x1b[32mpackage\x1b[0m", "build output line here with some text")
}

func Benchmark__JoinHorizontal_MultiLine(b *testing.B) {
	leftBuf := buffer.NewLinesBuf()
	defer leftBuf.Release()

	rightBuf := buffer.NewLinesBuf()
	defer rightBuf.Release()

	for row := range 20 {
		leftBuf.WriteLine1(fmt.Appendf(nil, "\x1b[3%dmphase-%d\x1b[0m", row%6, row))
		rightBuf.WriteLine1(fmt.Appendf(nil, "output for phase %d with some content here", row))
	}

	benchmarkJoinHorizontalBufs(b, leftBuf, rightBuf)
}
