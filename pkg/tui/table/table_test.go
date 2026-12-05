package table

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
)

func strLines(s ...string) [][]byte {
	out := make([][]byte, len(s))
	for i, v := range s {
		out[i] = []byte(v)
	}

	return out
}

func strRows(rows ...[]string) [][][]byte {
	out := make([][][]byte, len(rows))
	for i, row := range rows {
		out[i] = strLines(row...)
	}

	return out
}

func stripANSI(s string) string {
	return string(style.StripANSI([]byte(s)))
}

func borderedTestConfig(width int, headers ...string) Config {
	return Config{Width: width, Border: style.NormalBorder(), Headers: strLines(headers...)}
}

func renderTableText(tbl *Table) string {
	return buffer.LinesBufToStringForTests(tbl.Render())
}

func TestNew_Defaults(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})

	assert.Equal(t, 0, tbl.cfg.Width, "Default width should be 0")
	assert.False(t, tbl.bordered, "Default bordered should be false")
	assert.Equal(t, -1, tbl.SelectedIndex(), "Default SelectedIndex should be -1")
}

func TestTable_Empty(t *testing.T) {
	t.Parallel()

	assert.Empty(t, renderTableText(New(Config{})), "Empty table should return empty string")
}

func TestTable_RenderFragments(t *testing.T) {
	t.Parallel()

	type fragments struct {
		present []string
		absent  []string
	}

	check := func(name string, cfg Config, rows [][][]byte, want fragments) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tbl := New(cfg)
			if rows != nil {
				tbl.SetRows(rows)
			}

			got := renderTableText(tbl)
			for _, fragment := range want.present {
				assert.Contains(t, got, fragment)
			}

			for _, fragment := range want.absent {
				assert.NotContains(t, got, fragment)
			}
		})
	}

	check("headers only without border", Config{Headers: strLines("Name", "Value")}, nil,
		fragments{present: []string{"Name", "Value"}})
	check("headers and rows with border", borderedTestConfig(20, "Name", "Value"),
		strRows([]string{"key1", "val1"}, []string{"key2", "val2"}),
		fragments{present: []string{"┌", "└", "┬"}})
	check("rows only with border", Config{Width: 20, Border: style.NormalBorder()},
		strRows([]string{"a", "b"}, []string{"c", "d"}),
		fragments{present: []string{"┌", "└"}})

	headers := strLines("A", "B")
	rows := strRows([]string{"1", "2"})
	check("headers and rows without border", Config{Headers: headers}, rows,
		fragments{absent: []string{"┌", "│"}})
	check("hidden border", Config{Border: style.HiddenBorder(), Headers: headers}, rows,
		fragments{absent: []string{"│"}})

	columns := borderedTestConfig(20, "A", "B")
	columns.ColumnStyles = []style.Style{
		style.NewStyle().Foreground(style.Color("#8BE9FD")),
		style.NewStyle().Foreground(style.Color("#FF5555")),
	}
	check("column foregrounds", columns, strRows([]string{"x", "y"}),
		fragments{present: []string{"\x1b[38;2;139;233;253m", "\x1b[38;2;255;85;85m"}})

	border := borderedTestConfig(20, "A")
	border.BorderStyle = style.NewStyle().Foreground(style.Color("#FF0000"))
	check("border foreground", border, strRows([]string{"x"}),
		fragments{present: []string{"\x1b[38;2;255;0;0m"}})
}

func TestTable_RenderWidth(t *testing.T) {
	t.Parallel()

	check := func(name string, cfg Config, rows [][][]byte, wantWidth int) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tbl := New(cfg).SetRows(rows)
			for line := range strings.SplitSeq(stripANSI(renderTableText(tbl)), "\n") {
				assert.Equal(t, wantWidth, style.CellWidth([]byte(line)), "line %q", line)
			}
		})
	}

	rows := strRows([]string{"1", "2"})
	check("expands to fill", borderedTestConfig(30, "A", "B"), rows, 30)
	check("fills width without border", Config{Width: 20, Headers: strLines("A", "B")}, rows, 20)

	fixed := borderedTestConfig(20, "A", "B", "C")
	fixed.ColumnStyles = []style.Style{style.NewStyle().Width(5), style.NewStyle(), style.NewStyle().Width(10)}
	check("mixes fixed and flexible columns", fixed, strRows([]string{"a", "bb", "c"}), 20)
}

func TestTable_WidthShrinksToShrink(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(12, "LongHeader1", "LongHeader2")
	tbl := New(cfg).SetRows(strRows([]string{"longcontent1", "longcontent2"}))

	for line := range strings.SplitSeq(stripANSI(renderTableText(tbl)), "\n") {
		assert.LessOrEqual(t, style.CellWidth([]byte(line)), 14, "line %q", line)
	}
}

func TestTable_Rows(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Headers: strLines("A")})
	tbl.SetRows(strRows([]string{"1"}, []string{"2"}, []string{"3"}))

	assert.Len(t, tbl.rows, 3, "Rows count mismatch")
}

func TestTable_Wrap(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Wrap: true})
	assert.True(t, tbl.cfg.Wrap, "Wrap(true) should set wrap = true")
}

func TestTable_WrapFalse_Truncates(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(10, "A")).SetRows(strRows([]string{"abcdefghijXYZ"}))

	for line := range strings.SplitSeq(stripANSI(renderTableText(tbl)), "\n") {
		content := strings.Trim(line, "│ ")
		assert.NotEqual(t, "abcdefghijXYZ", content, "Content should have been truncated")
	}
}

func TestTable_CalculateColumnWidths(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Headers: strLines("Name", "Value")})
	tbl.SetRows(strRows([]string{"longkey", "v"}))

	widths := make([]int, 2)
	tbl.contentWidths(widths)

	assert.GreaterOrEqual(t, widths[0], 7, "Col 0 width too small")
	assert.GreaterOrEqual(t, widths[1], 5, "Col 1 width too small")
}

//nolint:funlen // Keep all eight width-vector fixtures with their shared assertions.
func TestTable_DistributedWidthVectors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		cfg         Config
		styleWidths []int
		rows        [][][]byte
		want        []int
	}{
		{
			name:        "growth favors first shortest including empty columns",
			cfg:         borderedTestConfig(8, "", "fixed", ""),
			styleWidths: []int{0, 1},
			want:        []int{2, 1, 1},
		},
		{
			name: "shrink widest down through floor half of available",
			cfg:  Config{Width: 7, Headers: strLines("aaa", "bbbb", "ccc")},
			want: []int{2, 2, 3},
		},
		{
			name: "shrink by original median after wide pass",
			cfg:  Config{Width: 11, Headers: strLines("aaaaaa", "bbbb", "cccc")},
			want: []int{4, 3, 4},
		},
		{
			name: "shrink first widest once no column exceeds its median",
			cfg:  Config{Width: 4, Headers: strLines("a", "b", "c", "d", "e")},
			want: []int{0, 1, 1, 1, 1},
		},
		{
			name:        "fixed overflow leaves no room for flexible columns",
			cfg:         borderedTestConfig(5, "abc", "fixed", ""),
			styleWidths: []int{0, 3},
			want:        []int{0, 3, 0},
		},
		{
			name:        "all fixed columns can overflow",
			cfg:         Config{Width: 2, Headers: strLines("a", "bbbb")},
			styleWidths: []int{3, 1},
			want:        []int{3, 1},
		},
		{
			name:        "unset width keeps fixed and scanned widths with ragged rows",
			cfg:         Config{Headers: strLines("header", "wide", "h", "")},
			styleWidths: []int{0, 2, -1},
			rows:        strRows([]string{"solo"}, []string{"a", "b", "data", "", "ignored"}),
			want:        []int{6, 2, 4, 0},
		},
		{
			name: "no columns",
			cfg:  Config{Width: 5},
			want: nil,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			cfg := testCase.cfg
			for _, w := range testCase.styleWidths {
				cfg.ColumnStyles = append(cfg.ColumnStyles, style.NewStyle().Width(w))
			}

			tbl := New(cfg).SetRows(testCase.rows)
			assert.Equal(t, testCase.want, tbl.distributeWidths(tbl.numCols()))
		})
	}
}

func TestTable_WidthVectorsAcrossRenders(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(15))
	tbl.SetRows(strRows([]string{"aaaaaa", "bbbb", "cccc"}, []string{"x", "y", "z"}))
	_ = tbl.Render()
	require.Equal(t, []int{4, 3, 4}, tbl.colWidths)

	tbl.SetRows(strRows([]string{"a", "bbbb", "cccc"}, []string{"x", "y", "z"}))
	out := tbl.Render()
	require.Equal(t, []int{3, 4, 4}, tbl.colWidths)
	assert.Equal(t, "│x  │y   │z   │", stripANSI(string(out.Line(2))))

	tbl.ApplyTheme(Config{Width: 4, ColumnStyles: []style.Style{{}, style.NewStyle().Width(2)}})
	tbl.SetRows(strRows([]string{"", "long"}))
	_ = tbl.Render()
	require.Equal(t, []int{2, 2}, tbl.colWidths)

	tbl.ApplyTheme(Config{Width: 5})
	tbl.SetRows(strRows([]string{"", "", ""}))
	_ = tbl.Render()
	assert.Equal(t, []int{2, 2, 1}, tbl.colWidths)
}

func TestTable_HeaderRowConstant(t *testing.T) {
	t.Parallel()

	assert.Equal(t, -1, HeaderRow, "HeaderRow constant mismatch")
}

func TestTable_SelectionBackground(t *testing.T) {
	t.Parallel()

	tbl := selectedTestTable(borderedTestConfig(20, "A", "B"), []string{"x", "y"}, []string{"z", "w"})
	assert.Contains(t, renderTableText(tbl), testSelectionBG, "Selected row missing background color")
}

func TestTable_HandleNavigation(t *testing.T) {
	t.Parallel()

	rows := strRows([]string{"a"}, []string{"b"}, []string{"c"})
	withRows := func(count int) *Table {
		return New(Config{}).SetRows(rows[:count])
	}

	initial := withRows(3)
	assert.True(t, initial.HandleNavigation("right", false), "right with no selection should select first row")
	assert.Equal(t, 0, initial.SelectedIndex(), "After initial right: SelectedIndex mismatch")

	horizontal := withRows(3)
	horizontal.Select(1)
	assert.True(t, horizontal.HandleNavigation("right", false), "right should succeed")
	assert.Equal(t, 2, horizontal.SelectedIndex(), "After right: SelectedIndex mismatch")
	assert.True(t, horizontal.HandleNavigation("left", false), "left should succeed")
	assert.Equal(t, 1, horizontal.SelectedIndex(), "After left: SelectedIndex mismatch")

	boundary := withRows(2)
	boundary.Select(0)
	assert.False(t, boundary.HandleNavigation("left", false), "left at index 0 should fail")
	boundary.Select(1)
	assert.False(t, boundary.HandleNavigation("right", false), "right at last index should fail")

	assert.False(t, New(Config{}).HandleNavigation("right", false), "Navigation on empty table should fail")

	innerViewport := withRows(2)
	innerViewport.Select(0)
	assert.False(t, innerViewport.HandleNavigation("right", true), "Navigation with active inner viewport should fail")

	vertical := withRows(3)
	vertical.Select(1)
	assert.False(t, vertical.HandleNavigation("up", false), "up key should not be handled by table navigation")
	assert.False(t, vertical.HandleNavigation("down", false), "down key should not be handled by table navigation")
	assert.Equal(t, 1, vertical.SelectedIndex(), "SelectedIndex should remain 1")
}

func TestTable_ZoneMarkersInOutput(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Width: 10}).SetZonePrefix("test-tbl")
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "z", "Zone markers should appear in output")
}

func TestTable_SelectionBackgroundNoOuterBorderBg(t *testing.T) {
	t.Parallel()

	line := selectedTestRow(t, borderedTestConfig(20, "A", "B"), "x", "y")

	before, _, ok := strings.Cut(line, "│")
	if ok {
		assert.NotContains(t, before, testSelectionBG, "selection bg before left border: %q", line)
	}

	if rightBorderIdx := strings.LastIndex(line, "│"); rightBorderIdx >= 0 {
		assert.NotContains(t, line[rightBorderIdx:], testSelectionBG, "selection bg after right border: %q", line)
	}
}

func TestTable_SelectionBackgroundWithFgColor(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(20, "A", "B")
	cfg.ColumnStyles = []style.Style{style.NewStyle().Foreground(style.Color("#8BE9FD")), style.NewStyle()}
	selLine := selectedTestRow(t, cfg, "x", "y")
	count := strings.Count(selLine, testSelectionBG)
	assert.GreaterOrEqual(t, count, 2, "Selection bg should be re-emitted after cell resets")
}

func TestTable_SelectionBackgroundCoversPadding(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(40, "A", "B")
	cfg.ColumnStyles = []style.Style{style.NewStyle().Width(10), style.NewStyle().Width(15)}
	selLine := selectedTestRow(t, cfg, "x", "yyy")
	x := strings.LastIndex(selLine, "x")
	require.GreaterOrEqual(t, x, 0)
	assert.Contains(t, selLine[x+1:], testSelectionBG, "padding after 'x' missing selection bg: %q", selLine)
}

func TestTable_SelectionBackgroundCoversInnerSeparators(t *testing.T) {
	t.Parallel()

	line := selectedTestRow(t, borderedTestConfig(30, "A", "B", "C"), "x", "y", "z")
	parts := strings.Split(line, "│")
	require.GreaterOrEqual(t, len(parts), 3, "Expected at least 3 parts split by │")
	assert.NotContains(t, parts[0], testSelectionBG, "left outer border must not have selection bg: %q", line)
	assert.NotContains(t, parts[len(parts)-1], testSelectionBG, "right outer border must not have selection bg: %q", line)

	innerPart := strings.Join(parts[1:len(parts)-1], "│")

	innerSeps := strings.Count(innerPart, "│")
	if innerSeps > 0 {
		assert.GreaterOrEqual(t, strings.Count(innerPart, testSelectionBG), innerSeps, "inner separators should have sel bg")
	}
}

const testSelectionBG = "\x1b[48;2;51;51;51m"

func selectedTestTable(cfg Config, rows ...[]string) *Table {
	cfg.SelectionBackground = style.Color("#333333")
	tbl := New(cfg).SetRows(strRows(rows...))
	tbl.Select(0)

	return tbl
}

func selectedTestRow(t *testing.T, cfg Config, cells ...string) string {
	t.Helper()

	tbl := selectedTestTable(cfg, cells)
	for line := range strings.SplitSeq(renderTableText(tbl), "\n") {
		plain := stripANSI(line)

		found := true
		for _, cell := range cells {
			found = found && strings.Contains(plain, cell)
		}

		if found {
			return line
		}
	}

	t.Fatal("could not find selected data row")

	return ""
}

func TestTable_HandleMouseClick_OutsideClickDoesNotDeselect(t *testing.T) {
	t.Parallel()

	tbl := New(Config{}).SetZonePrefix("test")
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))
	tbl.Select(0)

	buf := buffer.NewLinesBufDiff()
	buf.WriteLine([]byte("no zones here"))
	buf.WriteLine([]byte("another line"))

	changed := tbl.HandleMouseClick(zeroterm.MouseClickMsg{X: 0, Y: 0, Lines: buf})

	assert.False(t, changed, "HandleMouseClick should return false when clicking outside rows")
	assert.Equal(t, 0, tbl.SelectedIndex(), "SelectedIndex should remain unchanged after outside click")
}

func TestTable_HandleMouseClick_ToggleSelectedRow(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Border:       style.NormalBorder(),
		BorderStyle:  style.NewStyle(),
		ColumnStyles: []style.Style{style.NewStyle()},
	}).SetZonePrefix("test")
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))

	// Render to populate zone markers, then copy into a LinesBufDiff
	// (the type MouseClickMsg.Lines expects).
	rendered := tbl.Render()
	require.NotZero(t, rendered.Len())

	buf := buffer.NewLinesBufDiff()
	buf.AppendFrom(rendered)

	// Click the first data row (Y=1: top border is Y=0, no headers).
	clickMsg := zeroterm.MouseClickMsg{X: 1, Y: 1, Lines: buf}
	changed := tbl.HandleMouseClick(clickMsg)
	assert.True(t, changed, "first click should select the row")
	assert.Equal(t, 0, tbl.SelectedIndex(), "row 0 should be selected")

	// Click the same row again to toggle it off.
	changed = tbl.HandleMouseClick(clickMsg)
	assert.True(t, changed, "second click on selected row should deselect it")
	assert.Equal(t, -1, tbl.SelectedIndex(), "row should be deselected after toggle click")
}

func TestTable_FixedWidthColumnsNotShrunk(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(10, "A", "B", "C")
	fixed := style.NewStyle().Width(5)
	cfg.ColumnStyles = []style.Style{fixed, fixed, fixed}
	tbl := New(cfg).SetRows(strRows([]string{"a", "b", "c"}))

	assert.NotEmpty(t, renderTableText(tbl), "Table should render even with overflow")
}

func TestTable_FixedWidthRespected(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(20, "Idx", "Name")
	cfg.ColumnStyles = []style.Style{style.NewStyle().Width(4).Align(style.Right), style.NewStyle()}
	tbl := New(cfg).SetRows(strRows([]string{"1", "test"}))

	for line := range strings.SplitSeq(stripANSI(renderTableText(tbl)), "\n") {
		if strings.Contains(line, "1") && strings.Contains(line, "test") {
			assert.Contains(t, line, "   1", "Fixed-width column should be right-aligned")
		}
	}
}

func TestTable_SetRows_PreservesSelection(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}, []string{"c"}))
	tbl.Select(1)

	require.Equal(t, 1, tbl.SelectedIndex(), "Select(1) → SelectedIndex mismatch")

	tbl.SetRows(strRows([]string{"x"}, []string{"y"}))

	assert.Equal(t, 1, tbl.SelectedIndex(), "SetRows should preserve selection")
	assert.Len(t, tbl.rows, 2, "After SetRows: len mismatch")
}

func TestTable_SetRows_PerRowCacheDiff(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(20, "A", "B"))
	tbl.SetRows(strRows([]string{"a", "b"}, []string{"c", "d"}, []string{"e", "f"}))

	result1 := renderTableText(tbl)

	tbl.SetRows(strRows([]string{"a", "b"}, []string{"c", "d"}, []string{"e", "f"}))
	result2 := renderTableText(tbl)

	assert.Equal(t, result1, result2, "Same data should produce same output")

	tbl.SetRows(strRows([]string{"a", "b"}, []string{"CHANGED", "d"}, []string{"e", "f"}))
	result3 := renderTableText(tbl)

	assert.Contains(t, result3, "CHANGED", "Changed row should appear in output")
}

func TestTable_SetRows_RowCountChange_FullRebuild(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(20, "A"))
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))
	_ = renderTableText(tbl)

	tbl.SetRows(strRows([]string{"a"}, []string{"b"}, []string{"c"}))
	result := renderTableText(tbl)

	assert.Contains(t, result, "c", "Full rebuild should include new row data")
}

func TestTable_SetRows_ColWidthChange_InvalidatesAllRows(t *testing.T) {
	t.Parallel()

	cfg := borderedTestConfig(20, "A", "B")
	cfg.ColumnStyles = []style.Style{{}, {}}
	tbl := New(cfg)

	tbl.SetRows(strRows([]string{"WWWWWWWWWW", "x"}, []string{"y", "z"}))
	_ = renderTableText(tbl)

	tbl.SetRows(strRows([]string{"a", "x"}, []string{"y", "z"}))
	result := renderTableText(tbl)

	visible := stripANSI(result)
	lines := strings.SplitSeq(visible, "\n")

	for line := range lines {
		if line == "" {
			continue
		}

		lineWidth := style.CellWidth([]byte(line))
		assert.Equal(t, 20, lineWidth, "Line width mismatch")
	}
}
