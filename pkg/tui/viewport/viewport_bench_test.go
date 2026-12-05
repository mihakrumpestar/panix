package viewport

import (
	"fmt"
	"strings"
	"testing"

	bubbles "charm.land/bubbles/v2/viewport"
	"codeberg.org/tslocum/cview"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const (
	viewportBenchWidth = 80
	largeBenchHeight   = 24
	largeBenchLines    = 1000
	largeBenchOffset   = 500
	smallBenchHeight   = 8
	smallBenchLines    = 50

	// Include the final legal offset in each cycle.
	largeBenchScrollOffsets = largeBenchLines - largeBenchHeight + 1
	smallBenchScrollOffsets = smallBenchLines - smallBenchHeight + 1
)

type benchViewSize struct {
	height, lines, fixedOffset int
}

type benchViewMode struct {
	styled, scroll bool
}

var (
	largeBenchView = benchViewSize{height: largeBenchHeight, lines: largeBenchLines, fixedOffset: largeBenchOffset}
	smallBenchView = benchViewSize{height: smallBenchHeight, lines: smallBenchLines, fixedOffset: 20}

	fixedPlainView      = benchViewMode{}
	fixedStyledView     = benchViewMode{styled: true}
	scrollingPlainView  = benchViewMode{scroll: true}
	scrollingStyledView = benchViewMode{styled: true, scroll: true}
)

func (mode benchViewMode) lines(count int, styledLines func(int) []string) []string {
	if mode.styled {
		return styledLines(count)
	}

	return makeStringLines(count)
}

func makeStringLines(n int) []string {
	lines := make([]string, n)
	for i := range n {
		lines[i] = "line of text with some content that is reasonably long for testing purposes " + string(rune('A'+i%26))
	}

	return lines
}

// makeStringANSILines mixes ANSI-styled source lines and colored log output
// with plain text.
func makeStringANSILines(n int) []string {
	lines := make([]string, n)
	for idx := range n {
		switch {
		case idx%10 == 0:
			lines[idx] = "\x1b[1;34msrc/\x1b[0m \x1b[32mwide-unicode-here\x1b[0m package with a longer description"
		case idx%3 == 0:
			lines[idx] = fmt.Sprintf("\x1b[3%dmline %d: colored text with escape sequences\x1b[0m and plain suffix", idx%6, idx)
		default:
			lines[idx] = fmt.Sprintf("line %d: plain text with some content that is reasonably long for testing", idx)
		}
	}

	return lines
}

// cview color names matching ANSI 30-35 used in makeStringANSILines.
var cviewColorNames = []string{"black", "red", "green", "yellow", "blue", "magenta"}

// makeCviewColorLines creates n lines using cview's [color]text[-] tag format,
// matching the visual intent of makeStringANSILines: periodic styled source lines,
// colored text every 3rd line, and plain text otherwise.
func makeCviewColorLines(n int) []string {
	lines := make([]string, n)
	for idx := range n {
		switch {
		case idx%10 == 0:
			lines[idx] = "[blue::b]src/[-] [green]wide-unicode-here[-] package with a longer description"
		case idx%3 == 0:
			lines[idx] = fmt.Sprintf("[%s]line %d: colored text with escape sequences[-] and plain suffix", cviewColorNames[idx%6], idx)
		default:
			lines[idx] = fmt.Sprintf("line %d: plain text with some content that is reasonably long for testing", idx)
		}
	}

	return lines
}

// mustInitScreen creates a mock screen for cview's Draw and closes it after timing.
func mustInitScreen(b *testing.B, height int) tcell.Screen {
	b.Helper()

	mt := vt.NewMockTerm(vt.MockOptSize{X: vt.Col(viewportBenchWidth), Y: vt.Row(height)})

	scr, err := tcell.NewTerminfoScreenFromTty(mt)
	if err != nil {
		panic(fmt.Sprintf("create screen from mock tty: %v", err))
	}

	err = scr.Init()
	if err != nil {
		panic(fmt.Sprintf("init screen: %v", err))
	}

	b.Cleanup(scr.Fini)

	return scr
}

// newCviewTV disables cview's scrollbar to match the plain viewport cases.
func newCviewTV(height int) *cview.TextView {
	textView := cview.NewTextView()
	textView.SetRect(0, 0, viewportBenchWidth, height)
	textView.SetScrollBarVisibility(cview.ScrollBarNever)

	return textView
}

func cviewWithContent(height int, lines []string, colored bool) *cview.TextView {
	text := strings.Join(lines, "\n")

	textView := newCviewTV(height)
	if colored {
		textView.SetDynamicColors(true)
	}

	textView.SetText(text)

	return textView
}

// --- New (viewport creation) ---

func Benchmark__New(b *testing.B) {
	for b.Loop() {
		_ = New(WithWidth(viewportBenchWidth), WithHeight(largeBenchHeight))
	}
}

func Benchmark_Bubbles__New(b *testing.B) {
	for b.Loop() {
		_ = bubbles.New(bubbles.WithWidth(viewportBenchWidth), bubbles.WithHeight(largeBenchHeight))
	}
}

// --- New + set content (typical usage) ---
// Keep SetContentLines in benchmark names to group implementations together.

func Benchmark__NewAndSetContentLines(b *testing.B) {
	lines := strLines(makeStringLines(largeBenchLines)...)
	defer lines.Release()

	b.ResetTimer()

	for b.Loop() {
		mdl := New(WithWidth(viewportBenchWidth), WithHeight(largeBenchHeight))
		_ = mdl.SetContentBuf(lines)
	}
}

func Benchmark_Bubbles__NewAndSetContentLines(b *testing.B) {
	lines := makeStringLines(largeBenchLines)

	b.ResetTimer()

	for b.Loop() {
		mdl := bubbles.New(bubbles.WithWidth(viewportBenchWidth), bubbles.WithHeight(largeBenchHeight))
		mdl.SetContentLines(lines)
	}
}

// --- Set content (reuse viewport) ---

func Benchmark__SetContentLines(b *testing.B) {
	lines := strLines(makeStringLines(largeBenchLines)...)
	defer lines.Release()

	mdl := New(WithWidth(viewportBenchWidth), WithHeight(largeBenchHeight))

	b.ResetTimer()

	for b.Loop() {
		_ = mdl.SetContentBuf(lines)
	}
}

func Benchmark_Bubbles__SetContentLines(b *testing.B) {
	lines := makeStringLines(largeBenchLines)
	mdl := bubbles.New(bubbles.WithWidth(viewportBenchWidth), bubbles.WithHeight(largeBenchHeight))

	b.ResetTimer()

	for b.Loop() {
		mdl.SetContentLines(lines)
	}
}

// --- View (large, 1000 lines) ---

func Benchmark__View(b *testing.B) {
	benchViewportView(b, largeBenchView, fixedPlainView)
}

func Benchmark_Bubbles__View(b *testing.B) {
	benchBubblesView(b, largeBenchView, fixedPlainView)
}

func Benchmark__ViewANSI(b *testing.B) {
	benchViewportView(b, largeBenchView, fixedStyledView)
}

func Benchmark_Bubbles__ViewANSI(b *testing.B) {
	benchBubblesView(b, largeBenchView, fixedStyledView)
}

func Benchmark__ViewANSIScroll(b *testing.B) {
	benchViewportView(b, largeBenchView, scrollingStyledView)
}

func Benchmark_Bubbles__ViewANSIScroll(b *testing.B) {
	benchBubblesView(b, largeBenchView, scrollingStyledView)
}

func Benchmark__ViewScroll(b *testing.B) {
	benchViewportView(b, largeBenchView, scrollingPlainView)
}

func Benchmark_Bubbles__ViewScroll(b *testing.B) {
	benchBubblesView(b, largeBenchView, scrollingPlainView)
}

// --- View (small, 50 lines) ---

func Benchmark__ViewSmall(b *testing.B) {
	benchViewportView(b, smallBenchView, fixedPlainView)
}

func Benchmark_Bubbles__ViewSmall(b *testing.B) {
	benchBubblesView(b, smallBenchView, fixedPlainView)
}

func Benchmark__ViewSmallANSI(b *testing.B) {
	benchViewportView(b, smallBenchView, fixedStyledView)
}

func Benchmark_Bubbles__ViewSmallANSI(b *testing.B) {
	benchBubblesView(b, smallBenchView, fixedStyledView)
}

func Benchmark__ViewSmallANSIScroll(b *testing.B) {
	benchViewportView(b, smallBenchView, scrollingStyledView)
}

func Benchmark_Bubbles__ViewSmallANSIScroll(b *testing.B) {
	benchBubblesView(b, smallBenchView, scrollingStyledView)
}

func Benchmark__ViewSmallScroll(b *testing.B) {
	benchViewportView(b, smallBenchView, scrollingPlainView)
}

func Benchmark_Bubbles__ViewSmallScroll(b *testing.B) {
	benchBubblesView(b, smallBenchView, scrollingPlainView)
}

func benchViewportView(b *testing.B, size benchViewSize, mode benchViewMode) {
	b.Helper()

	lines := mode.lines(size.lines, makeStringANSILines)
	mdl := testViewport(b, viewportBenchWidth, size.height, strLines(lines...))

	// Separate scroll loops keep the modulo divisors constant during timing.
	switch {
	case !mode.scroll:
		mdl.SetYOffset(size.fixedOffset)

		b.ResetTimer()

		for b.Loop() {
			_ = mdl.Render()
		}
	case size.height == smallBenchHeight:
		b.ResetTimer()

		for i := range b.N {
			mdl.SetYOffset(i % smallBenchScrollOffsets)
			_ = mdl.Render()
		}
	default:
		b.ResetTimer()

		for i := range b.N {
			mdl.SetYOffset(i % largeBenchScrollOffsets)
			_ = mdl.Render()
		}
	}
}

func benchBubblesView(b *testing.B, size benchViewSize, mode benchViewMode) {
	b.Helper()

	lines := mode.lines(size.lines, makeStringANSILines)
	mdl := bubbles.New(bubbles.WithWidth(viewportBenchWidth), bubbles.WithHeight(size.height))
	mdl.SetContentLines(lines)

	switch {
	case !mode.scroll:
		mdl.SetYOffset(size.fixedOffset)

		b.ResetTimer()

		for b.Loop() {
			_ = mdl.View()
		}
	case size.height == smallBenchHeight:
		b.ResetTimer()

		for i := range b.N {
			mdl.SetYOffset(i % smallBenchScrollOffsets)
			_ = mdl.View()
		}
	default:
		b.ResetTimer()

		for i := range b.N {
			mdl.SetYOffset(i % largeBenchScrollOffsets)
			_ = mdl.View()
		}
	}
}

// --- Content append (most common TUI pattern: logs grow) ---

func appendBenchViewport() (Viewport, *buffer.LinesBuf) {
	content := strLines(makeStringANSILines(500)...)
	mdl := New(WithWidth(viewportBenchWidth), WithHeight(largeBenchHeight))
	_ = mdl.SetContentBuf(content)

	return mdl, content
}

func Benchmark__SetContentLines_Append(b *testing.B) {
	mdl, content := appendBenchViewport()
	defer content.Release()

	b.ResetTimer()

	for i := range b.N {
		for j := range 5 {
			content.WriteLine1(fmt.Appendf(nil, "\x1b[32mnew line %d\x1b[0m appended content here", i*5+j))
		}

		_ = mdl.SetContentBuf(content)
	}
}

func Benchmark__SetContentLines_Append_ThenView(b *testing.B) {
	mdl, content := appendBenchViewport()
	defer content.Release()

	_ = mdl.Render()

	b.ResetTimer()

	for i := range b.N {
		for j := range 5 {
			content.WriteLine1(fmt.Appendf(nil, "\x1b[32mnew line %d\x1b[0m appended content here", i*5+j))
		}

		_ = mdl.SetContentBuf(content)
		_ = mdl.Render()
	}
}

// --- Scrollbar benchmarks (measures renderUnborderedInto with scrollbar) ---

func Benchmark__ViewScrollbar(b *testing.B) {
	lines := makeStringANSILines(largeBenchLines)
	mdl := testViewport(b, viewportBenchWidth, largeBenchHeight, strLines(lines...), testScrollbar())
	mdl.SetYOffset(largeBenchOffset)
	_ = mdl.Render()

	b.ResetTimer()

	for i := range b.N {
		mdl.SetYOffset((largeBenchOffset + i) % largeBenchScrollOffsets)
		mdl.InvalidateCache()
		_ = mdl.Render()
	}
}

func Benchmark__ViewScrollbarSmall(b *testing.B) {
	lines := makeStringANSILines(smallBenchLines)
	mdl := testViewport(b, viewportBenchWidth, smallBenchHeight, strLines(lines...), testScrollbar())
	_ = mdl.Render()

	b.ResetTimer()

	for i := range b.N {
		mdl.SetYOffset(i % smallBenchScrollOffsets)
		mdl.InvalidateCache()
		_ = mdl.Render()
	}
}

func Benchmark__SetContentLines_FullReplace(b *testing.B) {
	mdl := testViewport(b, viewportBenchWidth, largeBenchHeight, strLines(makeStringANSILines(500)...))

	b.ResetTimer()

	for range b.N {
		lines := strLines(makeStringANSILines(500)...)
		_ = mdl.SetContentBuf(lines)
		lines.Release()
	}
}

// cview draws cells to a tcell screen, while our viewport and Bubbles return
// a LinesBuf and a string, respectively. cview's "ANSI" cases use its own
// dynamic color tags to compare the same styled text.

func Benchmark_Cview__New(b *testing.B) {
	for b.Loop() {
		_ = newCviewTV(largeBenchHeight)
	}
}

func Benchmark_Cview__NewAndSetContentLines(b *testing.B) {
	text := strings.Join(makeStringLines(largeBenchLines), "\n")

	b.ResetTimer()

	for b.Loop() {
		textView := newCviewTV(largeBenchHeight)
		textView.SetText(text)
	}
}

func Benchmark_Cview__SetContentLines(b *testing.B) {
	text := strings.Join(makeStringLines(largeBenchLines), "\n")
	textView := newCviewTV(largeBenchHeight)

	b.ResetTimer()

	for b.Loop() {
		textView.SetText(text)
	}
}

// --- Cview View (large, 1000 lines) ---

func Benchmark_Cview__View(b *testing.B) {
	benchCviewView(b, largeBenchView, fixedPlainView)
}

func Benchmark_Cview__ViewANSI(b *testing.B) {
	benchCviewView(b, largeBenchView, fixedStyledView)
}

func Benchmark_Cview__ViewANSIScroll(b *testing.B) {
	benchCviewView(b, largeBenchView, scrollingStyledView)
}

func Benchmark_Cview__ViewScroll(b *testing.B) {
	benchCviewView(b, largeBenchView, scrollingPlainView)
}

// --- Cview View (small, 50 lines) ---

func Benchmark_Cview__ViewSmall(b *testing.B) {
	benchCviewView(b, smallBenchView, fixedPlainView)
}

func Benchmark_Cview__ViewSmallANSI(b *testing.B) {
	benchCviewView(b, smallBenchView, fixedStyledView)
}

func Benchmark_Cview__ViewSmallANSIScroll(b *testing.B) {
	benchCviewView(b, smallBenchView, scrollingStyledView)
}

func Benchmark_Cview__ViewSmallScroll(b *testing.B) {
	benchCviewView(b, smallBenchView, scrollingPlainView)
}

func benchCviewView(b *testing.B, size benchViewSize, mode benchViewMode) {
	b.Helper()

	lines := mode.lines(size.lines, makeCviewColorLines)

	textView := cviewWithContent(size.height, lines, mode.styled)
	if !mode.scroll {
		textView.ScrollTo(size.fixedOffset, 0)
	}

	screen := mustInitScreen(b, size.height)

	switch {
	case !mode.scroll:
		b.ResetTimer()

		for b.Loop() {
			textView.Draw(screen)
		}
	case size.height == smallBenchHeight:
		b.ResetTimer()

		for i := range b.N {
			textView.ScrollTo(i%smallBenchScrollOffsets, 0)
			textView.Draw(screen)
		}
	default:
		b.ResetTimer()

		for i := range b.N {
			textView.ScrollTo(i%largeBenchScrollOffsets, 0)
			textView.Draw(screen)
		}
	}
}

// cview appends through its io.Writer, while SetContentBuf takes all current lines.

func Benchmark_Cview__SetContentLines_Append(b *testing.B) {
	textView := cviewWithContent(largeBenchHeight, makeCviewColorLines(500), true)

	b.ResetTimer()

	for i := range b.N {
		for j := range 5 {
			_, _ = fmt.Fprintf(textView, "\n[green]new line %d[-] appended content here", i*5+j)
		}
	}
}

func Benchmark_Cview__SetContentLines_Append_ThenView(b *testing.B) {
	textView := cviewWithContent(largeBenchHeight, makeCviewColorLines(500), true)
	screen := mustInitScreen(b, largeBenchHeight)
	textView.Draw(screen) // Build initial index

	b.ResetTimer()

	for i := range b.N {
		for j := range 5 {
			_, _ = fmt.Fprintf(textView, "\n[green]new line %d[-] appended content here", i*5+j)
		}

		textView.Draw(screen)
	}
}

func Benchmark_Cview__SetContentLines_FullReplace(b *testing.B) {
	textView := newCviewTV(largeBenchHeight)
	textView.SetDynamicColors(true)
	textView.SetText(strings.Join(makeCviewColorLines(500), "\n"))

	b.ResetTimer()

	for range b.N {
		textView.SetText(strings.Join(makeCviewColorLines(500), "\n"))
	}
}
