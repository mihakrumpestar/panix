package style

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
)

func Benchmark__JoinHorizontal_Top_SameHeight(b *testing.B) {
	blocks := strsToLineBufs("📋 ", "BUILD", " (1.23s)")
	defer releaseLineBufs(blocks)

	b.ResetTimer()

	for b.Loop() {
		buf := buffer.NewLinesBuf()
		JoinHorizontalBufs(buf, Top, blocks...)
		buf.Release()
	}
}

func Benchmark_Lipgloss__JoinHorizontal_Top_SameHeight(b *testing.B) {
	icon := "📋 "
	label := "BUILD"
	dur := " (1.23s)"

	b.ResetTimer()

	for b.Loop() {
		_ = lipgloss.JoinHorizontal(lipgloss.Top, icon, label, dur)
	}
}

func Benchmark__JoinHorizontal_Top_DiffHeight(b *testing.B) {
	blocks := strsToLineBufs("📋 \n   ", "flake1\nflake2\nflake3", " (1.23s)")
	defer releaseLineBufs(blocks)

	b.ResetTimer()

	for b.Loop() {
		buf := buffer.NewLinesBuf()
		JoinHorizontalBufs(buf, Top, blocks...)
		buf.Release()
	}
}

func Benchmark_Lipgloss__JoinHorizontal_Top_DiffHeight(b *testing.B) {
	icon := "📋 \n   "
	label := "flake1\nflake2\nflake3"
	dur := " (1.23s)"

	b.ResetTimer()

	for b.Loop() {
		_ = lipgloss.JoinHorizontal(lipgloss.Top, icon, label, dur)
	}
}

func Benchmark__JoinHorizontal_Top_WithANSI(b *testing.B) {
	sty := NewStyle().Foreground(Color("#8BE9FD"))

	blocks := strsToLineBufs(
		string(sty.RenderLine([]byte("📋 "))),
		string(sty.RenderLine([]byte("flake1\nflake2\nflake3"))),
		string(sty.RenderLine([]byte(" (1.23s)"))),
	)
	defer releaseLineBufs(blocks)

	b.ResetTimer()

	for b.Loop() {
		buf := buffer.NewLinesBuf()
		JoinHorizontalBufs(buf, Top, blocks...)
		buf.Release()
	}
}

func Benchmark_Lipgloss__JoinHorizontal_Top_WithANSI(b *testing.B) {
	ls := lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD"))
	icon := ls.Render("📋 ")
	label := ls.Render("flake1\nflake2\nflake3")
	dur := ls.Render(" (1.23s)")

	b.ResetTimer()

	for b.Loop() {
		_ = lipgloss.JoinHorizontal(lipgloss.Top, icon, label, dur)
	}
}
