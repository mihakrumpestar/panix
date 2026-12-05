package buffer

import "testing"

func filledBenchmarkLines(prefix string, count int) *LinesBuf {
	buf := NewLinesBuf()
	for i := range count {
		buf.WriteLine([]byte(prefix + string(rune('A'+i%26))))
	}

	return buf
}

const longBenchmarkLine = "line of text with some content that is reasonably long for testing purposes "

func Benchmark__Lines(b *testing.B) {
	buf := filledBenchmarkLines(longBenchmarkLine, 100)

	b.ResetTimer()

	for b.Loop() {
		lines := buf.Lines()
		_ = lines
	}
}

func Benchmark__Line(b *testing.B) {
	buf := filledBenchmarkLines(longBenchmarkLine, 100)

	b.ResetTimer()

	for b.Loop() {
		for i := range buf.Len() {
			line := buf.Line(i)
			_ = line
		}
	}
}

func Benchmark__LineSmall(b *testing.B) {
	buf := filledBenchmarkLines("short line ", 10)

	b.ResetTimer()

	for b.Loop() {
		for i := range buf.Len() {
			line := buf.Line(i)
			_ = line
		}
	}
}
