package style

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	benchPink                 = "#FF79C6"
	benchCyan                 = "#8BE9FD"
	benchRenderBuildLabel     = "📋BUILD"
	benchRenderLongLineLength = 200
)

type renderBenchCase struct {
	input      string
	foreground string
	bold       bool
}

var (
	benchRenderSingleLine = renderBenchCase{input: benchRenderBuildLabel, foreground: benchPink}
	benchRenderMultiLine  = renderBenchCase{input: "line1\nline2\nline3", foreground: benchPink}
	benchRenderLongLine   = renderBenchCase{input: strings.Repeat("x", benchRenderLongLineLength), foreground: benchPink}
	benchRenderEmoji      = renderBenchCase{input: "📁 flake1  (0.50s)", foreground: benchCyan, bold: true}
)

func Benchmark__Render_SingleLine(b *testing.B) {
	benchmarkRender(b, benchRenderSingleLine)
}

func Benchmark_Lipgloss__Render_SingleLine(b *testing.B) {
	benchmarkLipglossRender(b, benchRenderSingleLine)
}

func Benchmark__Render_MultiLine(b *testing.B) {
	benchmarkRender(b, benchRenderMultiLine)
}

func Benchmark_Lipgloss__Render_MultiLine(b *testing.B) {
	benchmarkLipglossRender(b, benchRenderMultiLine)
}

func Benchmark__Render_LongLine(b *testing.B) {
	benchmarkRender(b, benchRenderLongLine)
}

func Benchmark_Lipgloss__Render_LongLine(b *testing.B) {
	benchmarkLipglossRender(b, benchRenderLongLine)
}

func Benchmark__Render_WithEmoji(b *testing.B) {
	benchmarkRender(b, benchRenderEmoji)
}

func Benchmark_Lipgloss__Render_WithEmoji(b *testing.B) {
	benchmarkLipglossRender(b, benchRenderEmoji)
}

func benchmarkRender(b *testing.B, workload renderBenchCase) {
	b.Helper()

	sty := NewStyle().Foreground(Color(workload.foreground))

	if workload.bold {
		sty = sty.Bold(true)
	}

	input := testTextBuf(workload.input)
	defer input.Release()

	for b.Loop() {
		buf := buffer.NewLinesBuf()
		sty.RenderIntoBuf(buf, input)
		buf.Release()
	}
}

func benchmarkLipglossRender(b *testing.B, workload renderBenchCase) {
	b.Helper()

	sty := lipgloss.NewStyle().Foreground(lipgloss.Color(workload.foreground))

	if workload.bold {
		sty = sty.Bold(true)
	}

	input := workload.input

	for b.Loop() {
		_ = sty.Render(input)
	}
}

// --- RenderLine benchmarks ---

func Benchmark__RenderLine_Colored(b *testing.B) {
	benchmarkRenderLine(b, NewStyle().Foreground(Color(benchPink)), benchRenderBuildLabel)
}

func Benchmark__RenderLine_NoStyle(b *testing.B) {
	benchmarkRenderLine(b, NewStyle(), "simple text")
}

func Benchmark__RenderLine_ColoredBold(b *testing.B) {
	benchmarkRenderLine(b, NewStyle().Foreground(Color(benchPink)).Bold(true), "📋 flake1  (0.50s)")
}

func Benchmark__RenderLine_Layout(b *testing.B) {
	sty := NewStyle().Foreground(Color(benchPink)).Padding(1, 1).Border(NormalBorder())
	benchmarkRenderLine(b, sty, benchRenderBuildLabel)
}

func Benchmark__RenderLine_ANSIRestyle(b *testing.B) {
	colored := NewStyle().Foreground(Color(benchPink)).RenderLine([]byte(benchRenderLongLine.input))
	benchmarkRenderLine(b, NewStyle().Faint(true), string(colored))
}

func benchmarkRenderLine(b *testing.B, sty Style, input string) {
	b.Helper()

	line := []byte(input)

	for b.Loop() {
		_ = sty.RenderLine(line)
	}
}
