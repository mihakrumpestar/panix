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

	got := buffer.LinesBufToStringForTests(New(Config{}).Render())
	assert.Empty(t, got, "Empty table should return empty string")
}

func TestTable_HeadersOnly_NoBorder(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Headers: strLines("Name", "Value")})
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "Name", "Headers-only table should contain header text")
	assert.Contains(t, got, "Value", "Headers-only table should contain header text")
}

func TestTable_HeadersAndRows_WithBorder(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(20, "Name", "Value"))
	tbl.SetRows(strRows([]string{"key1", "val1"}, []string{"key2", "val2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "┌", "Bordered table missing top-left corner")
	assert.Contains(t, got, "└", "Bordered table missing bottom-left corner")
	assert.Contains(t, got, "┬", "Bordered table missing header separator")
}

func TestTable_RowsOnly_WithBorder(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Width: 20, Border: style.NormalBorder()})
	tbl.SetRows(strRows([]string{"a", "b"}, []string{"c", "d"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "┌", "Bordered table missing top border")
	assert.Contains(t, got, "└", "Bordered table missing bottom border")
}

func TestTable_NoBorder(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Headers: strLines("A", "B")})
	tbl.SetRows(strRows([]string{"1", "2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.NotContains(t, got, "┌", "No-border table should not contain border chars")
	assert.NotContains(t, got, "│", "No-border table should not contain border chars")
}

func TestTable_WidthExpandsToFill(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(30, "A", "B"))
	tbl.SetRows(strRows([]string{"1", "2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	for line := range strings.SplitSeq(visible, "\n") {
		lineWidth := style.CellWidth([]byte(line))
		assert.Equal(t, 30, lineWidth)
	}
}

func TestTable_WidthShrinksToShrink(t *testing.T) {
	t.Parallel()

	tbl := New(borderedTestConfig(12, "LongHeader1", "LongHeader2"))
	tbl.SetRows(strRows([]string{"longcontent1", "longcontent2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	for line := range strings.SplitSeq(visible, "\n") {
		lineWidth := style.CellWidth([]byte(line))
		assert.LessOrEqual(t, lineWidth, 14, "Line too wide: width=%d", lineWidth)
	}
}

func TestTable_WidthNoBorder(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Width: 20, Headers: strLines("A", "B")})
	tbl.SetRows(strRows([]string{"1", "2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	for line := range strings.SplitSeq(visible, "\n") {
		lineWidth := style.CellWidth([]byte(line))
		assert.Equal(t, 20, lineWidth, "Line width mismatch")
	}
}

func TestTable_ColumnStyles(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Width:   20,
		Border:  style.NormalBorder(),
		Headers: strLines("A", "B"),
		ColumnStyles: []style.Style{
			style.NewStyle().Foreground(style.Color("#8BE9FD")),
			style.NewStyle().Foreground(style.Color("#FF5555")),
		},
	})
	tbl.SetRows(strRows([]string{"x", "y"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "\x1b[38;2;139;233;253m", "Column 0 missing fg color")
	assert.Contains(t, got, "\x1b[38;2;255;85;85m", "Column 1 missing fg color")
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

	tbl := New(Config{Width: 10, Border: style.NormalBorder(), Headers: strLines("A")})
	tbl.SetRows(strRows([]string{"abcdefghijXYZ"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	for line := range strings.SplitSeq(visible, "\n") {
		content := strings.Trim(line, "│ ")
		assert.NotEqual(t, "abcdefghijXYZ", content, "Content should have been truncated")
	}
}

func TestTable_BorderStyle(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Width:       20,
		Border:      style.NormalBorder(),
		BorderStyle: style.NewStyle().Foreground(style.Color("#FF0000")),
		Headers:     strLines("A"),
	})
	tbl.SetRows(strRows([]string{"x"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "\x1b[38;2;255;0;0m", "BorderStyle color not applied to border")
}

func TestTable_CalculateColumnWidths(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Headers: strLines("Name", "Value")})
	tbl.SetRows(strRows([]string{"longkey", "v"}))

	widths := make([]int, 2)
	tbl.contentWidths(2, widths)

	assert.GreaterOrEqual(t, widths[0], 7, "Col 0 width too small")
	assert.GreaterOrEqual(t, widths[1], 5, "Col 1 width too small")
}

func TestTable_HiddenBorder(t *testing.T) {
	t.Parallel()

	tbl := New(Config{Border: style.HiddenBorder(), Headers: strLines("A", "B")})
	tbl.SetRows(strRows([]string{"1", "2"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.NotContains(t, got, "│", "HiddenBorder should not render vertical bars")
}

func TestTable_HeaderRowConstant(t *testing.T) {
	t.Parallel()

	assert.Equal(t, -1, HeaderRow, "HeaderRow constant mismatch")
}

func TestTable_SelectionBackground(t *testing.T) {
	t.Parallel()

	selBg := style.Color("#333333")
	tbl := New(Config{
		Width:               20,
		Border:              style.NormalBorder(),
		SelectionBackground: selBg,
		Headers:             strLines("A", "B"),
	})
	tbl.SetRows(strRows([]string{"x", "y"}, []string{"z", "w"}))
	tbl.Select(0)
	got := buffer.LinesBufToStringForTests(tbl.Render())

	assert.Contains(t, got, "\x1b[48;2;51;51;51m", "Selected row missing background color")
}

func TestTable_HandleNavigation(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}, []string{"c"}))
	tbl.Select(1)

	assert.True(t, tbl.HandleNavigation("right", false), "right should succeed")
	assert.Equal(t, 2, tbl.SelectedIndex(), "After right: SelectedIndex mismatch")
	assert.True(t, tbl.HandleNavigation("left", false), "left should succeed")
	assert.Equal(t, 1, tbl.SelectedIndex(), "After left: SelectedIndex mismatch")
}

func TestTable_HandleNavigation_InitialSelection(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}, []string{"c"}))

	assert.True(t, tbl.HandleNavigation("right", false), "right with no selection should select first row")
	assert.Equal(t, 0, tbl.SelectedIndex(), "After initial right: SelectedIndex mismatch")
}

func TestTable_HandleNavigation_Boundary(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))
	tbl.Select(0)

	assert.False(t, tbl.HandleNavigation("left", false), "left at index 0 should fail")

	tbl.Select(1)

	assert.False(t, tbl.HandleNavigation("right", false), "right at last index should fail")
}

func TestTable_HandleNavigation_NoRows(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})

	assert.False(t, tbl.HandleNavigation("right", false), "Navigation on empty table should fail")
}

func TestTable_HandleNavigation_ActiveInnerViewport(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}))
	tbl.Select(0)

	assert.False(t, tbl.HandleNavigation("right", true), "Navigation with active inner viewport should fail")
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

func selectedTestRow(t *testing.T, cfg Config, cells ...string) string {
	t.Helper()

	cfg.SelectionBackground = style.Color("#333333")
	tbl := New(cfg)
	tbl.SetRows(strRows(cells))
	tbl.Select(0)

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

func TestTable_HandleNavigation_UpDownIgnored(t *testing.T) {
	t.Parallel()

	tbl := New(Config{})
	tbl.SetRows(strRows([]string{"a"}, []string{"b"}, []string{"c"}))
	tbl.Select(1)

	assert.False(t, tbl.HandleNavigation("up", false), "up key should not be handled by table navigation")
	assert.False(t, tbl.HandleNavigation("down", false), "down key should not be handled by table navigation")
	assert.Equal(t, 1, tbl.SelectedIndex(), "SelectedIndex should remain 1")
}

func TestTable_FixedWidthColumns(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Width:   20,
		Border:  style.NormalBorder(),
		Headers: strLines("A", "B", "C"),
		ColumnStyles: []style.Style{
			style.NewStyle().Width(5),
			style.NewStyle(),
			style.NewStyle().Width(10),
		},
	})
	tbl.SetRows(strRows([]string{"a", "bb", "c"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	for line := range strings.SplitSeq(visible, "\n") {
		lineWidth := style.CellWidth([]byte(line))
		assert.Equal(t, 20, lineWidth, "Line width mismatch")
	}
}

func TestTable_FixedWidthColumnsNotShrunk(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Width:   10,
		Border:  style.NormalBorder(),
		Headers: strLines("A", "B", "C"),
		ColumnStyles: []style.Style{
			style.NewStyle().Width(5),
			style.NewStyle().Width(5),
			style.NewStyle().Width(5),
		},
	})
	tbl.SetRows(strRows([]string{"a", "b", "c"}))

	got := buffer.LinesBufToStringForTests(tbl.Render())
	assert.NotEmpty(t, got, "Table should render even with overflow")
}

func TestTable_FixedWidthRespected(t *testing.T) {
	t.Parallel()

	tbl := New(Config{
		Width:   20,
		Border:  style.NormalBorder(),
		Headers: strLines("Idx", "Name"),
		ColumnStyles: []style.Style{
			style.NewStyle().Width(4).Align(style.Right),
			style.NewStyle(),
		},
	})
	tbl.SetRows(strRows([]string{"1", "test"}))
	got := buffer.LinesBufToStringForTests(tbl.Render())

	visible := stripANSI(got)
	lines := strings.SplitSeq(visible, "\n")

	for line := range lines {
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
