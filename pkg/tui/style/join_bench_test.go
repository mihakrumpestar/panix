package style

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	benchJoinIcon     = "📋 "
	benchJoinBuild    = "BUILD"
	benchJoinTallIcon = benchJoinIcon + "\n   "
	benchJoinFlakes   = "flake1\nflake2\nflake3"
	benchJoinDuration = " (1.23s)"
)

func Benchmark__JoinHorizontal_Top_SameHeight(b *testing.B) {
	benchmarkJoinHorizontal(b, benchJoinIcon, benchJoinBuild, benchJoinDuration)
}

func Benchmark_Lipgloss__JoinHorizontal_Top_SameHeight(b *testing.B) {
	benchmarkLipglossJoinHorizontal(b, benchJoinIcon, benchJoinBuild, benchJoinDuration)
}

func Benchmark__JoinHorizontal_Top_DiffHeight(b *testing.B) {
	benchmarkJoinHorizontal(b, benchJoinTallIcon, benchJoinFlakes, benchJoinDuration)
}

func Benchmark_Lipgloss__JoinHorizontal_Top_DiffHeight(b *testing.B) {
	benchmarkLipglossJoinHorizontal(b, benchJoinTallIcon, benchJoinFlakes, benchJoinDuration)
}

func Benchmark__JoinHorizontal_Top_WithANSI(b *testing.B) {
	sty := NewStyle().Foreground(Color(benchCyan))

	benchmarkJoinHorizontal(b,
		string(sty.RenderLine([]byte(benchJoinIcon))),
		string(sty.RenderLine([]byte(benchJoinFlakes))),
		string(sty.RenderLine([]byte(benchJoinDuration))),
	)
}

func Benchmark_Lipgloss__JoinHorizontal_Top_WithANSI(b *testing.B) {
	sty := lipgloss.NewStyle().Foreground(lipgloss.Color(benchCyan))

	benchmarkLipglossJoinHorizontal(b, sty.Render(benchJoinIcon), sty.Render(benchJoinFlakes), sty.Render(benchJoinDuration))
}

func benchmarkJoinHorizontal(b *testing.B, input ...string) {
	b.Helper()

	blocks := strsToLineBufs(input...)
	defer releaseLineBufs(blocks)

	benchmarkJoinHorizontalBufs(b, blocks...)
}

func benchmarkJoinHorizontalBufs(b *testing.B, blocks ...*buffer.LinesBuf) {
	b.Helper()

	for b.Loop() {
		buf := buffer.NewLinesBuf()
		JoinHorizontalBufs(buf, Top, blocks...)
		buf.Release()
	}
}

func benchmarkLipglossJoinHorizontal(b *testing.B, blocks ...string) {
	b.Helper()

	for b.Loop() {
		_ = lipgloss.JoinHorizontal(lipgloss.Top, blocks...)
	}
}
