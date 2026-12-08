// Composite TUI benchmarks using zeroterm's line renderer, Bubbles/Lipgloss
// with Ultraviolet (Bubble Tea's renderer), and cview with tcell.
//
// The shared terminal fits 15 and 6 viewport rows, 12 tree rows, and a table
// with its header and all 10 data rows visible, separated by styled rules.
// Table contents and row order match; borders, spacing, and other cosmetics
// stay native to each renderer.
//
// After an untimed first draw, each iteration applies any scheduled update,
// composes the frame, and runs its native renderer. The same kind of mock VT
// consumes terminal bytes for all three renderers.
package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	bubbles "charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	lipglosstable "charm.land/lipgloss/v2/table"
	lipglosstree "charm.land/lipgloss/v2/tree"
	"codeberg.org/tslocum/cview"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/table"
	"github.com/mihakrumpestar/panix/pkg/tui/tree"
	"github.com/mihakrumpestar/panix/pkg/tui/viewport"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

const (
	benchWidth  = 200
	benchHeight = tableTop + tableFitHeight

	largeVPContentLines = 80
	largeVPVisibleLines = 15
	smallVPContentLines = 20
	smallVPVisibleLines = 6

	treeDepth        = 3
	treeBreadth      = 4
	treeVisibleLines = 12
	tableTop         = largeVPVisibleLines + smallVPVisibleLines + treeVisibleLines + 3
	tableRows        = 10
	tableWidth       = 80
	statusColumn     = 1
	separatorText    = "─── output ───"

	// Cview's table needs a border line before each row (header + data)
	// and one after the last row. Reserve that height for all adapters.
	tableFitHeight = 2*(tableRows+1) + 1

	separatorColor = "#6272A4"
	accentColor    = "#8BE9FD"
	doneColor      = "#50FA7B"
	runningColor   = "#F1FA8C"

	linesPerUpdate = 3
	randomPoolSize = 64
	benchRandSeed  = 42
)

var (
	tableHeaders = []string{"Name", "Status", "Time", "Arch"}
	statusTexts  = [...]string{"done", "running"}
	cviewColors  = [...]string{"black", "red", "green", "yellow", "blue", "magenta"}
)

type updateCadence int

const (
	updateNone         updateCadence = 0
	updateEveryFrame   updateCadence = 1
	updateQuarterFrame updateCadence = 4
)

type pipelineWorkload struct {
	cadence     updateCadence
	largeFrames [][]int
}

// Generate one shared set of line numbers. Framework adapters encode the same
// visible text and styling in their native formats before the timer starts.
func newPipelineWorkload(cadence updateCadence) pipelineWorkload {
	base := sequentialLines(largeVPContentLines)
	frames := [][]int{base}

	switch cadence {
	case updateEveryFrame:
		rng := rand.New(rand.NewPCG(benchRandSeed, benchRandSeed)) //nolint:gosec // Deterministic benchmark fixture.

		for i := 1; i < randomPoolSize; i++ {
			rows := make([]int, largeVPContentLines)
			for y := range rows {
				rows[y] = rng.IntN(10000)
			}

			frames = append(frames, rows)
		}
	case updateQuarterFrame:
		// Alternate two fixed-size frames. Only the bottom three rows of the
		// bottom-aligned viewport differ, even after long benchmark runs.
		alternate := append([]int(nil), base...)
		for y := len(alternate) - linesPerUpdate; y < len(alternate); y++ {
			alternate[y] += 10000
		}

		frames = append(frames, alternate)
	}

	return pipelineWorkload{cadence: cadence, largeFrames: frames}
}

type framePipeline struct {
	setFrame func(viewportFrame, status int)
	render   func()
}

type pipelineFactory func(testing.TB, pipelineWorkload, vt.MockTerm) framePipeline

func (w pipelineWorkload) warm(pipe framePipeline) {
	pipe.setFrame(0, 0)
	pipe.render()
}

func (w pipelineWorkload) draw(pipe framePipeline, frame int) {
	if w.cadence != updateNone && frame%int(w.cadence) == 0 {
		update := frame/int(w.cadence) + 1
		pipe.setFrame(update%len(w.largeFrames), update%len(statusTexts))
	}

	pipe.render()
}

func sequentialLines(n int) []int {
	lines := make([]int, n)
	for i := range lines {
		lines[i] = i
	}

	return lines
}

func benchLogLines(numbers []int, tagged bool) []string {
	lines := make([]string, len(numbers))
	for row, number := range numbers {
		switch {
		case number%10 == 0:
			pkg := fmt.Sprintf("src/pkg%-4d", number)
			prefix := "\x1b[1;34m" + pkg + "\x1b[0m \x1b[32mOK\x1b[0m"

			if tagged {
				prefix = "[blue::b]" + pkg + "[-] [green]OK[-]"
			}

			lines[row] = prefix + " package with a longer description that fills the line"
		case number%3 == 0:
			msg := fmt.Sprintf("line %d: colored text with escape sequences", number)
			prefix := fmt.Sprintf("\x1b[3%dm%s\x1b[0m", number%6, msg)

			if tagged {
				prefix = "[" + cviewColors[number%6] + "]" + msg + "[-]"
			}

			lines[row] = prefix + " and plain suffix to fill width"
		default:
			lines[row] = fmt.Sprintf("line %d: plain text with some content that is reasonably long for testing purposes here  ", number)
		}
	}

	return lines
}

func benchTableRows(status string) [][]string {
	rows := make([][]string, tableRows)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("item-%d", i), statusTexts[0], "1.23s", "x86_64"}
	}

	rows[0][statusColumn] = status

	return rows
}

// Build the same topology and labels through each library's node API.
func populateBenchTree[T any](root T, addChild func(parent T, path, label string, accent bool) T) {
	var addLevel func(parent T, path string, depth int)

	addLevel = func(parent T, path string, depth int) {
		if depth > treeDepth {
			return
		}

		label := fmt.Sprintf("node-d%d", depth)

		for i := range treeBreadth {
			childPath := fmt.Sprintf("%s/%d", path, i)
			child := addChild(parent, childPath, label, depth%2 == 1)
			addLevel(child, childPath, depth+1)
		}
	}
	addLevel(root, "root", 1)
}

func newZerotermPipeline(tb testing.TB, workload pipelineWorkload, terminal vt.MockTerm) framePipeline {
	tb.Helper()
	startPipelineTerminal(tb, terminal)

	largeVP := viewport.New(viewport.WithWidth(benchWidth), viewport.WithHeight(largeVPVisibleLines), viewport.WithMain())
	smallVP := viewport.New(viewport.WithWidth(benchWidth), viewport.WithHeight(smallVPVisibleLines), viewport.WithMain())
	small := buffer.NewLinesBuf()
	fillZerotermBenchLines(small, sequentialLines(smallVPContentLines))
	_ = smallVP.SetContentBuf(small)

	largeFrames := make([]buffer.LinesBuf, len(workload.largeFrames))
	for i, numbers := range workload.largeFrames {
		fillZerotermBenchLines(&largeFrames[i], numbers)
	}

	sep := style.NewStyle().Foreground(style.Color(separatorColor)).Bold(true)
	sepText := []byte(separatorText)
	root := benchZerotermTree()
	tb.Cleanup(root.Reset)

	tbl, tables := newZerotermBenchTable()
	cur, prev := buffer.NewLinesBufDiff(), buffer.NewLinesBufDiff()
	tb.Cleanup(cur.Release)
	tb.Cleanup(prev.Release)

	out := make([]byte, 0, 32768)

	return framePipeline{
		setFrame: func(frame, status int) {
			// A main viewport owns its pre-wrapped input, so it gets a copy.
			content := buffer.NewLinesBuf()
			content.CopyFrom(&largeFrames[frame])
			_ = largeVP.SetContentBuf(content)
			largeVP.GotoBottom()
			tbl.SetRows(tables[status])
		},
		render: func() {
			cur.Reset()
			cur.AppendFrom(largeVP.Render())
			sep.RenderLineInto(cur.LinesBuf, sepText)
			cur.AppendFrom(smallVP.Render())
			sep.RenderLineInto(cur.LinesBuf, sepText)
			writeZerotermBenchTree(cur, root)
			sep.RenderLineInto(cur.LinesBuf, sepText)
			cur.AppendFrom(tbl.Render())

			prevCount := prev.Len()

			diffs := cur.Diff(prev)
			if len(diffs) != 0 || cur.Len() < prevCount {
				out = zeroterm.RenderLines(out[:0], diffs, cur, prevCount, benchHeight)

				_, err := terminal.Write(out)
				if err != nil {
					tb.Fatal(err)
				}
			}

			cur, prev = prev, cur
		},
	}
}

func fillZerotermBenchLines(dst *buffer.LinesBuf, numbers []int) {
	for _, line := range benchLogLines(numbers, false) {
		dst.WriteString(line)
	}
}

func benchZerotermTree() *tree.Node {
	root := tree.NewTree(style.NewStyle().Foreground(style.Color(separatorColor)), 3, tree.DefaultGlyphs())
	populateBenchTree(root, func(parent *tree.Node, path, label string, accent bool) *tree.Node {
		if accent {
			label = "\x1b[1;36m" + label + "\x1b[0m"
		}

		return parent.Child(xpath.New(path), 1, func(_ int, _ *buffer.LinesBuf) *buffer.LinesBuf {
			node := buffer.NewLinesBuf()
			node.WriteString(label)

			return node
		})
	})

	return root
}

// Clip the tree before composition so the table is on screen.
func writeZerotermBenchTree(dst *buffer.LinesBufDiff, root *tree.Node) {
	rows := root.Render()
	for y := range min(rows.Len(), treeVisibleLines) {
		dst.Write(rows.Line(y))
	}
}

func newZerotermBenchTable() (*table.Table, [2][][][]byte) {
	headers := make([][]byte, len(tableHeaders))
	for i, header := range tableHeaders {
		headers[i] = []byte(header)
	}

	tbl := table.New(table.Config{
		Width:   tableWidth,
		Border:  style.NormalBorder(),
		Headers: headers,
		ColumnStyles: []style.Style{
			style.NewStyle().Foreground(style.Color(accentColor)),
		},
	})

	// SetRows retains its input, so give each status its own rows.
	statusStyles := [2]style.Style{
		style.NewStyle().Foreground(style.Color(doneColor)),
		style.NewStyle().Foreground(style.Color(runningColor)),
	}

	var tables [2][][][]byte

	for phase, status := range statusTexts {
		for rowIndex, row := range benchTableRows(status) {
			cells := make([][]byte, len(row))
			for j, text := range row {
				cells[j] = []byte(text)
			}

			cellStyle := statusStyles[0]

			if rowIndex == 0 {
				cellStyle = statusStyles[phase]
			}

			cells[statusColumn] = cellStyle.RenderLine(cells[statusColumn])
			tables[phase] = append(tables[phase], cells)
		}
	}

	return tbl, tables
}

func newBubbleteaPipeline(tb testing.TB, workload pipelineWorkload, terminal vt.MockTerm) framePipeline {
	tb.Helper()
	startPipelineTerminal(tb, terminal)

	largeVP := bubbles.New(bubbles.WithWidth(benchWidth), bubbles.WithHeight(largeVPVisibleLines))
	smallVP := bubbles.New(bubbles.WithWidth(benchWidth), bubbles.WithHeight(smallVPVisibleLines))
	smallVP.SetContentLines(benchLogLines(sequentialLines(smallVPContentLines), false))

	largeFrames := make([][]string, len(workload.largeFrames))
	for i, numbers := range workload.largeFrames {
		largeFrames[i] = benchLogLines(numbers, false)
	}

	sepStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(separatorColor)).Bold(true)
	treeText := benchLipglossTree()
	tbl, setStatus := newLipglossBenchTable()
	renderer := uv.NewTerminalRenderer(terminal, []string{"TERM=xterm-256color"})
	renderer.SetScrollOptim(true)

	screen := uv.NewScreenBuffer(benchWidth, benchHeight)

	var lastView string

	return framePipeline{
		setFrame: func(frame, status int) {
			largeVP.SetContentLines(largeFrames[frame])
			largeVP.GotoBottom()

			setStatus(status)
		},
		render: func() {
			sep := sepStyle.Render(separatorText)
			view := strings.Join([]string{
				largeVP.View(), sep, smallVP.View(), sep, treeText, sep, tbl.String(),
			}, "\n")
			// Bubble Tea skips terminal rendering when the view is unchanged.
			if view == lastView {
				return
			}

			lastView = view

			screen.Clear()
			uv.NewStyledString(view).Draw(screen, screen.Bounds())
			renderer.Render(screen.RenderBuffer)

			err := renderer.Flush()
			if err != nil {
				tb.Fatal(err)
			}
		},
	}
}

func newLipglossBenchTable() (*lipglosstable.Table, func(status int)) {
	nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(accentColor))
	statusStyles := [2]lipgloss.Style{
		lipgloss.NewStyle().Foreground(lipgloss.Color(doneColor)),
		lipgloss.NewStyle().Foreground(lipgloss.Color(runningColor)),
	}

	var data [2]*lipglosstable.StringData

	for i, status := range statusTexts {
		data[i] = lipglosstable.NewStringData(benchTableRows(status)...)
	}

	status := 0
	tbl := lipglosstable.New().
		Width(tableWidth).
		Border(lipgloss.NormalBorder()).
		Headers(tableHeaders...).
		StyleFunc(func(row, col int) lipgloss.Style {
			switch col {
			case 0:
				return nameStyle
			case statusColumn:
				if row == 0 {
					return statusStyles[status]
				}

				return statusStyles[0]
			default:
				return lipgloss.NewStyle()
			}
		})

	return tbl, func(nextStatus int) {
		status = nextStatus
		tbl.Data(data[status])
	}
}

func benchLipglossTree() string {
	conn := lipgloss.NewStyle().Foreground(lipgloss.Color(separatorColor))
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(accentColor)).Bold(true)
	styledNode := func(label string) *lipglosstree.Tree {
		return lipglosstree.Root(label).EnumeratorStyle(conn).IndenterStyle(conn)
	}
	root := styledNode("")
	populateBenchTree(root, func(parent *lipglosstree.Tree, _, label string, accent bool) *lipglosstree.Tree {
		if accent {
			label = accentStyle.Render(label)
		}

		child := styledNode(label)
		parent.Child(child)

		return child
	})

	// A static tree can be cached in a Bubble Tea model between View calls.
	rows := strings.SplitN(root.String(), "\n", treeVisibleLines+1)

	return strings.Join(rows[:min(len(rows), treeVisibleLines)], "\n")
}

func newCviewPipeline(tb testing.TB, workload pipelineWorkload, terminal vt.MockTerm) framePipeline {
	tb.Helper()

	screen, err := tcell.NewTerminfoScreenFromTty(terminal)
	if err != nil {
		tb.Fatalf("create screen from mock TTY: %v", err)
	}

	err = screen.Init()
	if err != nil {
		tb.Fatalf("init screen: %v", err)
	}

	tb.Cleanup(screen.Fini)

	logView := func() *cview.TextView {
		view := cview.NewTextView()
		view.SetScrollBarVisibility(cview.ScrollBarNever)
		view.SetDynamicColors(true)

		return view
	}
	largeTV, smallTV := logView(), logView()

	largeFrames := make([][]byte, len(workload.largeFrames))
	for i, numbers := range workload.largeFrames {
		largeFrames[i] = []byte(strings.Join(benchLogLines(numbers, true), "\n"))
	}

	smallTV.SetText(strings.Join(benchLogLines(sequentialLines(smallVPContentLines), true), "\n"))

	tbl := newCviewBenchTable()
	flex := newCviewBenchLayout(largeTV, smallTV, tbl)
	statusColors := [2]tcell.Color{color.XTerm2, color.XTerm11}

	return framePipeline{
		setFrame: func(frame, status int) {
			largeTV.SetBytes(largeFrames[frame])
			largeTV.ScrollToEnd()

			cell := tbl.GetCell(1, statusColumn)
			cell.SetText(statusTexts[status])
			cell.SetTextColor(statusColors[status])
			tbl.SetCell(1, statusColumn, cell)
		},
		render: func() {
			flex.Draw(screen)
			screen.Show()
		},
	}
}

func newCviewBenchLayout(largeTV, smallTV *cview.TextView, tbl *cview.Table) *cview.Flex {
	separator := func() *cview.TextView {
		tv := cview.NewTextView()
		tv.SetText("[blue::b]" + separatorText + "[-]")

		return tv
	}

	tableLayout := cview.NewFlex()
	tableLayout.SetDirection(cview.FlexColumn)
	tableLayout.AddItem(tbl, tableWidth, 0, false)

	flex := cview.NewFlex()
	flex.SetDirection(cview.FlexRow)
	flex.AddItem(largeTV, largeVPVisibleLines, 0, false)
	flex.AddItem(separator(), 1, 0, false)
	flex.AddItem(smallTV, smallVPVisibleLines, 0, false)
	flex.AddItem(separator(), 1, 0, false)
	flex.AddItem(benchCviewTree(), treeVisibleLines, 0, false)
	flex.AddItem(separator(), 1, 0, false)
	flex.AddItem(tableLayout, benchHeight-tableTop, 0, false)
	flex.SetRect(0, 0, benchWidth, benchHeight)

	return flex
}

func benchCviewTree() *cview.TreeView {
	root := cview.NewTreeNode("")
	root.SetExpanded(true)
	populateBenchTree(root, func(parent *cview.TreeNode, _, label string, accent bool) *cview.TreeNode {
		child := cview.NewTreeNode(label)
		child.SetExpanded(true)

		if accent {
			child.SetColor(color.XTerm6)
		}

		parent.AddChild(child)

		return child
	})

	view := cview.NewTreeView()
	view.SetRoot(root)
	view.SetCurrentNode(root)
	view.SetGraphics(true)
	view.SetGraphicsColor(color.XTerm6)
	view.SetTopLevel(1)

	return view
}

func newCviewBenchTable() *cview.Table {
	tbl := cview.NewTable()
	tbl.SetBorders(true)
	tbl.SetFixed(1, 0)

	for row, texts := range append([][]string{tableHeaders}, benchTableRows(statusTexts[0])...) {
		for col, text := range texts {
			cell := cview.NewTableCell(text)
			cell.SetExpansion(1)

			switch {
			case row == 0 || col == 0:
				cell.SetTextColor(color.XTerm6)
			case col == statusColumn:
				cell.SetTextColor(color.XTerm2)
			}

			tbl.SetCell(row, col, cell)
		}
	}

	return tbl
}

func newPipelineTerminal() vt.MockTerm {
	return vt.NewMockTerm(vt.MockOptSize{X: vt.Col(benchWidth), Y: vt.Row(benchHeight)})
}

// tcell manages its own TTY; the other renderers write to a VT we start here.
func startPipelineTerminal(tb testing.TB, terminal vt.MockTerm) {
	tb.Helper()

	err := terminal.Start()
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(func() { _ = terminal.Stop() })
}

func benchPipeline(b *testing.B, cadence updateCadence, newPipeline pipelineFactory) {
	b.Helper()
	b.ReportAllocs()

	w := newPipelineWorkload(cadence)
	pipe := newPipeline(b, w, newPipelineTerminal())
	w.warm(pipe)

	for frame := 0; b.Loop(); frame++ {
		w.draw(pipe, frame)
	}
}

func Benchmark__Pipeline_NoChange(b *testing.B) {
	benchPipeline(b, updateNone, newZerotermPipeline)
}

func Benchmark_Bubbletea__Pipeline_NoChange(b *testing.B) {
	benchPipeline(b, updateNone, newBubbleteaPipeline)
}

func Benchmark_Cview__Pipeline_NoChange(b *testing.B) {
	benchPipeline(b, updateNone, newCviewPipeline)
}

func Benchmark__Pipeline_EveryFrameUpdate(b *testing.B) {
	benchPipeline(b, updateEveryFrame, newZerotermPipeline)
}

func Benchmark_Bubbletea__Pipeline_EveryFrameUpdate(b *testing.B) {
	benchPipeline(b, updateEveryFrame, newBubbleteaPipeline)
}

func Benchmark_Cview__Pipeline_EveryFrameUpdate(b *testing.B) {
	benchPipeline(b, updateEveryFrame, newCviewPipeline)
}

func Benchmark__Pipeline_QuarterFrameUpdate(b *testing.B) {
	benchPipeline(b, updateQuarterFrame, newZerotermPipeline)
}

func Benchmark_Bubbletea__Pipeline_QuarterFrameUpdate(b *testing.B) {
	benchPipeline(b, updateQuarterFrame, newBubbleteaPipeline)
}

func Benchmark_Cview__Pipeline_QuarterFrameUpdate(b *testing.B) {
	benchPipeline(b, updateQuarterFrame, newCviewPipeline)
}

// Observe real rendered cells for each native path, including past frame 24
// where the old quarter-frame workload stopped changing.
func TestPipelineFrameCadence(t *testing.T) {
	t.Parallel()

	for _, framework := range []struct {
		name        string
		newPipeline pipelineFactory
	}{
		{"Zeroterm", newZerotermPipeline},
		{"Bubbletea", newBubbleteaPipeline},
		{"Cview", newCviewPipeline},
	} {
		t.Run(framework.name, func(t *testing.T) {
			t.Parallel()

			for _, scenario := range []struct {
				name    string
				cadence updateCadence
				frames  int
			}{
				{"NoChange", updateNone, 3},
				{"EveryFrameUpdate", updateEveryFrame, randomPoolSize + 1},
				{"QuarterFrameUpdate", updateQuarterFrame, 33},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					t.Parallel()

					w := newPipelineWorkload(scenario.cadence)
					term := newPipelineTerminal()
					pipe := framework.newPipeline(t, w, term)
					checkPipelineFrames(t, w, pipe, term, scenario.frames)
				})
			}
		})
	}
}

func checkPipelineFrames(t *testing.T, workload pipelineWorkload, pipe framePipeline, term vt.MockTerm, frames int) {
	t.Helper()

	workload.warm(pipe)
	checkPipelineTable(t, term, -1, "done")

	var viewportRows [largeVPVisibleLines]string

	for y := range viewportRows {
		viewportRows[y] = terminalRow(term, y)
	}

	for frame := range frames {
		workload.draw(pipe, frame)

		changed := 0

		for rowIndex, prev := range viewportRows {
			row := terminalRow(term, rowIndex)
			if row != prev {
				changed++
			}

			viewportRows[rowIndex] = row
		}

		checkPipelineUpdate(t, term, workload.cadence, frame, changed)
	}
}

func checkPipelineUpdate(t *testing.T, term vt.MockTerm, cadence updateCadence, frame, changed int) {
	t.Helper()

	wantRows, status := 0, "done"

	switch cadence {
	case updateEveryFrame:
		if changed == 0 {
			t.Fatalf("frame %d: every-frame viewport did not change", frame)
		}

		if frame%2 == 0 {
			status = "running"
		}
	case updateQuarterFrame:
		if frame%4 == 0 {
			wantRows = linesPerUpdate
		}

		if (frame/4)%2 == 0 {
			status = "running"
		}
	}

	if cadence != updateEveryFrame && changed != wantRows {
		t.Fatalf("frame %d: changed %d visible viewport rows, want %d", frame, changed, wantRows)
	}

	checkPipelineTable(t, term, frame, status)
}

func checkPipelineTable(t *testing.T, term vt.MockTerm, frame int, status string) {
	t.Helper()

	var got []string

	for screenRow := tableTop; screenRow < benchHeight; screenRow++ {
		// Treat box-drawing and block characters (borders and scrollbars) as spacing.
		row := strings.Map(func(r rune) rune {
			if '\u2500' <= r && r <= '\u259f' {
				return ' '
			}

			return r
		}, terminalRow(term, screenRow))
		if cells := strings.Fields(row); len(cells) > 0 {
			got = append(got, strings.Join(cells, " "))
		}
	}

	want := []string{strings.Join(tableHeaders, " ")}
	for _, row := range benchTableRows(status) {
		want = append(want, strings.Join(row, " "))
	}

	if !slices.Equal(got, want) {
		t.Fatalf("frame %d: visible table rows:\n got %q\nwant %q", frame, got, want)
	}
}

func terminalRow(term vt.MockTerm, y int) string {
	var row strings.Builder
	for x := range benchWidth {
		row.WriteString(term.GetCell(vt.Coord{X: vt.Col(x), Y: vt.Row(y)}).C)
	}

	return row.String()
}
