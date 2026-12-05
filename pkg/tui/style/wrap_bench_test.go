package style

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	benchWrapShortLine        = "hello world foo bar"
	benchWrapMultiLine        = "line1\nline2 word line3 more text here that needs wrapping"
	benchWrapParagraphRepeats = 20
	benchWrapNarrowWidth      = 20
	benchWrapParagraphWidth   = 80
	benchWrapANSIWidth        = 40
	benchWrapANSIPrefix       = "📋 flake1 "
	benchWrapANSIText         = "nix build .#nixosConfigurations.machine "
	benchWrapANSISuffix       = "(1.23s)"
)

var benchWrapLongParagraph = strings.Repeat("hello world foo bar baz ", benchWrapParagraphRepeats)

func Benchmark__Wrap_ShortLine(b *testing.B) {
	benchmarkWrap(b, benchWrapShortLine, benchWrapNarrowWidth)
}

func Benchmark_Lipgloss__Wrap_ShortLine(b *testing.B) {
	benchmarkLipglossWrap(b, benchWrapShortLine, benchWrapNarrowWidth)
}

func Benchmark__Wrap_LongParagraph(b *testing.B) {
	benchmarkWrap(b, benchWrapLongParagraph, benchWrapParagraphWidth)
}

func Benchmark_Lipgloss__Wrap_LongParagraph(b *testing.B) {
	benchmarkLipglossWrap(b, benchWrapLongParagraph, benchWrapParagraphWidth)
}

func Benchmark__Wrap_WithANSI(b *testing.B) {
	sty := NewStyle().Foreground(Color(benchCyan))
	input := string(sty.RenderLine([]byte(benchWrapANSIPrefix))) + benchWrapANSIText +
		string(sty.RenderLine([]byte(benchWrapANSISuffix)))

	benchmarkWrap(b, input, benchWrapANSIWidth)
}

func Benchmark_Lipgloss__Wrap_WithANSI(b *testing.B) {
	sty := lipgloss.NewStyle().Foreground(lipgloss.Color(benchCyan))
	input := sty.Render(benchWrapANSIPrefix) + benchWrapANSIText + sty.Render(benchWrapANSISuffix)

	benchmarkLipglossWrap(b, input, benchWrapANSIWidth)
}

func Benchmark__Wrap_MultiLine(b *testing.B) {
	benchmarkWrap(b, benchWrapMultiLine, benchWrapNarrowWidth)
}

func Benchmark_Lipgloss__Wrap_MultiLine(b *testing.B) {
	benchmarkLipglossWrap(b, benchWrapMultiLine, benchWrapNarrowWidth)
}

func benchmarkWrap(b *testing.B, input string, width int) {
	b.Helper()

	contentBuf := testTextBuf(input)

	buf := buffer.NewLinesBuf()

	for b.Loop() {
		WrapBuf(buf, contentBuf, width, "")
	}

	buf.Release()
	contentBuf.Release()
}

func benchmarkLipglossWrap(b *testing.B, input string, width int) {
	b.Helper()

	for b.Loop() {
		_ = lipgloss.Wrap(input, width, "")
	}
}
