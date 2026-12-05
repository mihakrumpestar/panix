package zeroterm

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	frameBenchWidth     = 200
	frameBenchHeight    = 50
	noFrameChanges      = 0
	fullFrameChanges    = 1
	quarterChangeStride = 4 // Every fourth row changes (13 of 50).
	plainFrameLine      = "line %d: plain text with some content that is reasonably long for testing purposes here  "
)

// Both variants have exactly 50 logical rows with the same mix of styles.
func benchFrameRows(changeStride int) [2][]string {
	rows := [2][]string{make([]string, frameBenchHeight), make([]string, frameBenchHeight)}
	for y := range frameBenchHeight {
		rows[0][y] = ansiFrameRow(y, y)
		rows[1][y] = rows[0][y]

		if changeStride != noFrameChanges && y%changeStride == 0 {
			rows[1][y] = ansiFrameRow(y, y+frameBenchHeight)
		}
	}

	return rows
}

func ansiFrameRow(y, number int) string {
	switch {
	case y%10 == 0:
		return fmt.Sprintf("\x1b[1;34msrc/pkg%-4d\x1b[0m \x1b[32mOK\x1b[0m package with a longer description that fills the line", number)
	case y%3 == 0:
		return fmt.Sprintf("\x1b[3%dmline %d: colored text with escape sequences\x1b[0m and plain suffix to fill width", y%6, number)
	default:
		return fmt.Sprintf(plainFrameLine, number)
	}
}

func benchZerotermFrames(b *testing.B, changeStride int) ([2]*buffer.LinesBufDiff, []int) {
	b.Helper()

	rows := benchFrameRows(changeStride)
	frames := [2]*buffer.LinesBufDiff{toLinesBuffer(rows[0]...), toLinesBuffer(rows[1]...)}

	for _, frame := range frames {
		b.Cleanup(frame.Release)

		if frame.Len() != frameBenchHeight {
			b.Fatalf("frame fixture has %d rows, want %d", frame.Len(), frameBenchHeight)
		}
	}

	prev := toLinesBuffer(rows[0]...)
	defer prev.Release()

	want := 0
	if changeStride != noFrameChanges {
		want = (frameBenchHeight + changeStride - 1) / changeStride
	}

	diffs := frames[1].Diff(prev)
	if len(diffs) != want {
		b.Fatalf("frame fixture changes %d rows, want %d", len(diffs), want)
	}

	return frames, diffs
}

func benchFrameOutput(b *testing.B) *os.File {
	b.Helper()

	out, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() { _ = out.Close() })

	return out
}

func newBenchUVFrameRenderer(b *testing.B, out io.Writer) func(uv.ScreenBuffer) {
	b.Helper()

	renderer := uv.NewTerminalRenderer(out, []string{"TERM=xterm-256color"})
	renderer.SetScrollOptim(true)

	return func(screen uv.ScreenBuffer) {
		renderer.Render(screen.RenderBuffer)

		err := renderer.Flush()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// Full pipeline: rebuild the model output, diff it, and write changes to the
// same kind of local sink for both renderers. Warm both transitions first.
func benchRenderPipe(b *testing.B, changes bool, render func(int)) {
	b.Helper()

	render(0)

	if changes {
		render(1)
		render(0)
	}

	phase := 0

	for b.Loop() {
		if changes {
			phase = 1 - phase
		}

		render(phase)
	}
}

func benchZerotermRenderPipe(b *testing.B, changeStride int) {
	b.Helper()

	frames, _ := benchZerotermFrames(b, changeStride)
	model := &frameTestModel{}
	prog := NewProgram(model)
	prog.width, prog.height = frameBenchWidth, frameBenchHeight
	prog.terminal = &Terminal{out: benchFrameOutput(b)}
	b.Cleanup(prog.frames[0].Release)
	b.Cleanup(prog.frames[1].Release)

	benchRenderPipe(b, changeStride != noFrameChanges, func(phase int) {
		model.frame = frames[phase]

		prog.renderFrame()
	})
}

func benchUVRenderPipe(b *testing.B, changeStride int) {
	b.Helper()

	rows := benchFrameRows(changeStride)
	render := newBenchUVFrameRenderer(b, benchFrameOutput(b))
	screen := uv.NewScreenBuffer(frameBenchWidth, frameBenchHeight)

	var lastView string

	benchRenderPipe(b, changeStride != noFrameChanges, func(phase int) {
		view := strings.Join(rows[phase], "\n")
		if view == lastView {
			return
		}

		lastView = view

		screen.Clear()
		uv.NewStyledString(view).Draw(screen, screen.Bounds())
		render(screen)
	})
}

func Benchmark__RenderPipe(b *testing.B) {
	benchZerotermRenderPipe(b, fullFrameChanges)
}

func Benchmark_Bubbletea__RenderPipe(b *testing.B) {
	benchUVRenderPipe(b, fullFrameChanges)
}

func Benchmark__RenderPipeNoChange(b *testing.B) {
	benchZerotermRenderPipe(b, noFrameChanges)
}

func Benchmark_Bubbletea__RenderPipeNoChange(b *testing.B) {
	benchUVRenderPipe(b, noFrameChanges)
}

// Render only: one transition per iteration from prepared frames.
func benchZerotermRenderLines(b *testing.B, changeStride int) {
	b.Helper()

	frames, diffs := benchZerotermFrames(b, changeStride)
	out := make([]byte, 0, 8192)
	out = RenderLines(out, diffs, frames[0], frameBenchHeight, frameBenchHeight)

	for phase := 1; b.Loop(); phase = 1 - phase {
		out = RenderLines(out[:0], diffs, frames[phase], frameBenchHeight, frameBenchHeight)
	}
}

func benchUVRenderLines(b *testing.B, changeStride int) {
	b.Helper()

	var (
		out     bytes.Buffer
		screens [2]uv.ScreenBuffer
	)

	render := newBenchUVFrameRenderer(b, &out)

	for phase, rows := range benchFrameRows(changeStride) {
		screen := uv.NewScreenBuffer(frameBenchWidth, frameBenchHeight)
		uv.NewStyledString(strings.Join(rows, "\n")).Draw(screen, screen.Bounds())
		screens[phase] = screen
	}

	render(screens[0])

	renderChange := func(phase int) {
		screen := screens[phase]
		// Render consumes dirty markers even though the prepared cells remain.
		for y := 0; y < frameBenchHeight; y += changeStride {
			screen.TouchLine(0, y, frameBenchWidth-1)
		}

		out.Reset()
		render(screen)
	}
	for _, phase := range [2]int{1, 0} {
		renderChange(phase)

		if out.Len() == 0 {
			b.Fatalf("prepared frame %d produced no terminal changes", phase)
		}
	}

	for phase := 1; b.Loop(); phase = 1 - phase {
		renderChange(phase)
	}
}

func Benchmark__RenderLinesFullChange(b *testing.B) {
	benchZerotermRenderLines(b, fullFrameChanges)
}

func Benchmark_Bubbletea__RenderLinesFullChange(b *testing.B) {
	benchUVRenderLines(b, fullFrameChanges)
}

func Benchmark__RenderLinesQuarterChange(b *testing.B) {
	benchZerotermRenderLines(b, quarterChangeStride)
}

func Benchmark_Bubbletea__RenderLinesQuarterChange(b *testing.B) {
	benchUVRenderLines(b, quarterChangeStride)
}

func benchZoneContent() string {
	rows := make([]string, frameBenchHeight)
	for y := range rows {
		rows[y] = fmt.Sprintf(plainFrameLine, y)
	}

	return strings.Join(rows, "\n")
}

func Benchmark__ZoneMark(b *testing.B) {
	content := []byte(benchZoneContent())
	id := NewZoneID()

	buf := buffer.NewLinesBuf()
	defer buf.Release()

	for b.Loop() {
		buf.Reset()
		id.MarkBuf(content, buf)
	}
}

var zoneOnce sync.Once

func Benchmark_Bubbletea__ZoneMark(b *testing.B) {
	zoneOnce.Do(zone.NewGlobal)

	content := benchZoneContent()

	for b.Loop() {
		_ = zone.Scan(zone.Mark("test-zone", content))
	}
}
