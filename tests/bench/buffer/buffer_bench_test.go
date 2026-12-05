package buffer_test

import (
	"bytes"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

var logRows = [][]byte{
	[]byte("\x1b[32m✓\x1b[0m system closure built"),
	[]byte("  copying closure to the target"),
	[]byte("  switching system generation"),
}

func writeLog(buf *buffer.LinesBuf, count int, last []byte) {
	buf.Reset()

	for i := range count {
		buf.WriteLine(logRows[i%len(logRows)])
	}

	buf.OverrideLastLine(last)
}

func benchmarkWriteReuse(b *testing.B, count int) {
	b.Helper()

	buf := buffer.NewLinesBuf()
	b.Cleanup(buf.Release)

	last := []byte("\x1b[32m✓\x1b[0m activation complete")
	writeLog(buf, count, last)

	if buf.Len() != count || !bytes.Equal(buf.Line(count-1), last) {
		b.Fatal("write workload did not fill and update the log")
	}

	for b.Loop() {
		writeLog(buf, count, last)
	}
}

func Benchmark__BufferWriteReuseShort(b *testing.B) { benchmarkWriteReuse(b, 1) }

func Benchmark__BufferWriteReuse80(b *testing.B) { benchmarkWriteReuse(b, 80) }

func Benchmark__BufferMixedDiff80(b *testing.B) {
	const rows, interval = 80, 4

	first, second := buffer.NewLinesBufDiff(), buffer.NewLinesBufDiff()
	b.Cleanup(first.Release)
	b.Cleanup(second.Release)

	updated := []byte("\x1b[32m✓\x1b[0m deployment completed")

	for i := range rows {
		line := logRows[i%len(logRows)]
		first.Write(line)

		if i%interval == 0 {
			line = updated
		}

		second.Write(line)
	}

	previous := buffer.NewLinesBufDiff()
	b.Cleanup(previous.Release)
	first.Diff(previous)

	if got := len(second.Diff(previous)); got != rows/interval {
		b.Fatalf("expected %d changed rows, got %d", rows/interval, got)
	}

	if got := len(first.Diff(previous)); got != rows/interval {
		b.Fatalf("expected %d changed rows on the return frame, got %d", rows/interval, got)
	}

	for b.Loop() {
		second.Diff(previous)
		first, second = second, first
	}
}
