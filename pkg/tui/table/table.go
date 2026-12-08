package table

import (
	"bytes"
	"slices"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/internal/selection"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
)

const HeaderRow = -1

// Config holds table configuration set by New or replaced wholesale by
// ApplyTheme. Changing fields afterwards has no effect; use Width for runtime
// width, SetRows for data, and ApplyTheme for re-styling.
type Config struct {
	Width               int
	Border              style.Border
	BorderStyle         style.Style
	Headers             [][]byte
	ColumnStyles        []style.Style
	Wrap                bool
	SelectionBackground style.Color
}

type Table struct {
	cfg Config

	rows     [][][]byte
	bordered bool

	selectedIndex int
	selBgStyle    style.Style
	zonePrefix    string
	rowZones      []zeroterm.ZoneID

	colWidths       []int
	colWidthsCached bool

	colAlign      []style.Position
	colAlignValid bool

	outDirty bool

	content *buffer.LinesBuf

	rowBuf *buffer.LineBuf

	borderVertical      []byte
	selBgBorderVertical []byte

	rowCache          []cachedRow
	rowCacheSel       int
	rowCacheColWidths []int

	structuralChange bool

	flexMedians []int
}

type cachedRow struct {
	cells [][]byte
	bytes []byte
}

func New(cfg Config) *Table {
	table := &Table{
		selectedIndex: -1,
		content:       buffer.NewLinesBuf(),
		rowBuf:        buffer.NewLineBuf(),
	}
	table.ApplyTheme(cfg)

	return table
}

// ApplyTheme replaces the configuration, rebuilds derived style bytes and
// invalidates every render cache. Selection state is preserved.
func (t *Table) ApplyTheme(cfg Config) {
	t.cfg = cfg
	t.bordered = len(cfg.Border.Vertical) > 0
	t.selBgStyle = style.NewStyle().Background(cfg.SelectionBackground)
	t.borderVertical = nil
	t.selBgBorderVertical = nil

	if t.bordered {
		t.borderVertical = cfg.BorderStyle.RenderLine(cfg.Border.Vertical)
		selBorderStyle := cfg.BorderStyle.Background(cfg.SelectionBackground)
		t.selBgBorderVertical = selBorderStyle.RenderLine(cfg.Border.Vertical)
	}

	t.invalidateCaches()
}

// Width updates the table width at runtime (e.g. on terminal resize).
// All other configuration is set via Config, either at construction time or
// through ApplyTheme.
func (t *Table) Width(w int) *Table {
	if t.cfg.Width == w {
		return t
	}

	t.cfg.Width = w
	t.colWidthsCached = false
	t.outDirty = true
	t.structuralChange = true

	return t
}

// SetRows replaces all row data, preserving selection. Identical data skips
// cache invalidation so the common re-render case allocates nothing.
func (t *Table) SetRows(rows [][][]byte) *Table {
	sameRows := len(rows) > 0 && len(t.rows) == len(rows) && &t.rows[0] == &rows[0]
	if sameRows || slices.EqualFunc(t.rows, rows, cellsEqual) {
		return t
	}

	t.rows = rows
	t.colWidthsCached = false
	t.outDirty = true

	return t
}

func (t *Table) SelectedIndex() int {
	return t.selectedIndex
}

func (t *Table) Select(idx int) {
	t.setSelection(min(max(idx, HeaderRow), len(t.rows)-1))
}

func (t *Table) Deselect() {
	t.setSelection(HeaderRow)
}

func (t *Table) SetZonePrefix(prefix string) *Table {
	t.zonePrefix = prefix
	t.outDirty = true
	t.rowZones = nil

	return t
}

// HandleMouseClick selects the clicked data row. A click on the selected row
// deselects it; clicks outside row zones do not. Returns whether selection
// changed.

func (t *Table) HandleMouseClick(msg zeroterm.MouseClickMsg) bool {
	if t.zonePrefix == "" {
		return false
	}

	zones := t.rowZones[:min(len(t.rows), len(t.rowZones))]

	return t.setSelection(selection.Click(t.selectedIndex, zones, msg))
}

// HandleNavigation processes left/right key navigation. Returns true if
// the navigation was consumed. Allows initial selection with left/right
// when nothing is selected.
func (t *Table) HandleNavigation(key string, hasActiveInnerViewport bool) bool {
	return t.setSelection(selection.Navigate(t.selectedIndex, len(t.rows), key, hasActiveInnerViewport))
}

// Render builds the table into the owned content buffer, returning the cached
// buffer with zero allocations when nothing changed. Callers must use AppendFrom
// or Line(i) and must not retain the pointer across frames.
//

func (t *Table) Render() *buffer.LinesBuf {
	if !t.outDirty {
		return t.content
	}

	t.content.Reset()

	numCols := t.numCols()
	if numCols == 0 {
		t.outDirty = false

		return t.content
	}

	colWidths := t.ensureColWidths(numCols)
	if !t.colAlignValid {
		t.updateColumnAlignment()
	}

	if t.zonePrefix != "" && len(t.rowZones) != len(t.rows) {
		t.updateZoneMarkers()
	}

	t.syncRowCache(colWidths)
	border := t.cfg.Border
	t.renderBorder(border.TopLeft, border.TopMid, border.TopRight, colWidths)

	if len(t.cfg.Headers) != 0 {
		t.buildRow(t.cfg.Headers, colWidths, HeaderRow)
		t.content.WriteLine1(t.rowBuf.Bytes())
		t.renderBorder(border.LeftMid, border.MidMid, border.RightMid, colWidths)
	}

	t.renderRows()
	t.renderBorder(border.BottomLeft, border.BottomMid, border.BottomRight, colWidths)
	t.outDirty = false

	return t.content
}

// RenderInto appends the table output to dst; use Render directly for the
// table's own buffer.
func (t *Table) RenderInto(dst *buffer.LinesBuf) {
	dst.AppendFrom(t.Render())
}

func (t *Table) setSelection(idx int) bool {
	if t.selectedIndex == idx {
		return false
	}

	t.selectedIndex = idx
	t.outDirty = true

	return true
}

// invalidateCaches marks all derived render state stale so the next Render
// rebuilds it from the current configuration and data.
func (t *Table) invalidateCaches() {
	t.colWidthsCached = false
	t.colAlignValid = false
	t.structuralChange = true
	t.outDirty = true
}

func (t *Table) ensureColWidths(numCols int) []int {
	if t.colWidthsCached && t.colWidths != nil {
		return t.colWidths
	}

	t.colWidths = t.distributeWidths(numCols)
	t.colWidthsCached = true

	return t.colWidths
}

func (t *Table) renderRows() {
	for rowIdx, row := range t.rowCache {
		if t.zonePrefix != "" && rowIdx < len(t.rowZones) {
			t.rowZones[rowIdx].MarkLine(row.bytes, t.content)
		} else {
			t.content.WriteLine1(row.bytes)
		}
	}
}

func (t *Table) updateColumnAlignment() {
	t.colAlign = resizeCache(t.colAlign, len(t.cfg.ColumnStyles))
	for i, sty := range t.cfg.ColumnStyles {
		t.colAlign[i] = sty.GetAlign()
	}

	t.colAlignValid = true
}

func (t *Table) updateZoneMarkers() {
	t.rowZones = resizeCache(t.rowZones, len(t.rows))
	for rowIdx := range t.rowZones {
		t.rowZones[rowIdx] = zeroterm.NewZoneID()
	}
}

// syncRowCache ensures rowCache[i] contains the rendered bytes for
// rows[i]. Only rows whose data or selection state changed since the
// last render are re-rendered; all others reuse their cached bytes.
func (t *Table) syncRowCache(colWidths []int) {
	numRows := len(t.rows)
	rebuild := t.structuralChange || t.rowCache == nil || len(t.rowCache) != numRows ||
		!slices.Equal(t.rowCacheColWidths, colWidths)

	if rebuild {
		t.rowCache = resizeCache(t.rowCache, numRows)
	}

	for rowIdx, row := range t.rows {
		selectedChanged := (rowIdx == t.rowCacheSel) != (rowIdx == t.selectedIndex)
		if rebuild || selectedChanged || !cellsEqual(t.rowCache[rowIdx].cells, row) {
			t.cacheRow(rowIdx, row, colWidths)
		}
	}

	if rebuild {
		// Keep a separate snapshot: width calculation reuses t.colWidths.
		t.rowCacheColWidths = resizeCache(t.rowCacheColWidths, len(colWidths))
		copy(t.rowCacheColWidths, colWidths)
		t.structuralChange = false
	}

	t.rowCacheSel = t.selectedIndex
}

func (t *Table) cacheRow(rowIdx int, row [][]byte, colWidths []int) {
	t.buildRow(row, colWidths, rowIdx)

	rendered := t.rowBuf.Bytes()
	target := &t.rowCache[rowIdx]
	target.bytes = resizeCache(target.bytes, len(rendered))
	copy(target.bytes, rendered)
	target.cells = row
}

func resizeCache[T any](items []T, size int) []T {
	if cap(items) < size {
		return make([]T, size)
	}

	return items[:size]
}

// buildRow renders a single row into t.rowBuf.
func (t *Table) buildRow(cells [][]byte, colWidths []int, rowIdx int) {
	selected := rowIdx >= 0 && rowIdx == t.selectedIndex
	innerBorder := t.borderVertical

	var padStyle style.Style

	if selected {
		innerBorder, padStyle = t.selBgBorderVertical, t.selBgStyle
	}

	t.rowBuf.Reset()
	t.rowBuf.Write(t.borderVertical)

	if selected {
		padStyle.AppendStyledLine(t.rowBuf, nil)
	}

	for colIdx, colWidth := range colWidths {
		if colIdx > 0 && t.bordered {
			t.rowBuf.Write(innerBorder)

			if selected {
				padStyle.AppendStyledLine(t.rowBuf, nil)
			}
		}

		var cell []byte
		if colIdx < len(cells) {
			cell = cells[colIdx]
		}

		sty, align := t.rowCellStyle(rowIdx, colIdx, selected)
		t.renderCell(cell, colWidth, align, sty, padStyle)
	}

	if selected {
		padStyle.AppendStyledLine(t.rowBuf, nil)
	}

	t.rowBuf.Write(t.borderVertical)
}

func (t *Table) rowCellStyle(rowIdx, colIdx int, selected bool) (style.Style, style.Position) {
	var (
		sty   style.Style
		align style.Position
	)

	if rowIdx != HeaderRow {
		sty = t.columnStyle(colIdx)
		if colIdx < len(t.colAlign) {
			align = t.colAlign[colIdx]
		}
	}

	if selected {
		sty = sty.Background(t.cfg.SelectionBackground)
	}

	return sty, align
}

// renderCell appends a single cell's content to t.rowBuf, handling alignment,
// truncation, wrapping, and ANSI sequences.
func (t *Table) renderCell(cell []byte, colWidth int, align style.Position, sty, padStyle style.Style) {
	if bytes.IndexByte(cell, '\n') >= 0 {
		sty = sty.Width(colWidth)
		if !t.cfg.Wrap {
			sty = sty.MaxWidth(colWidth).TruncateEllipsis(true)
		}

		tmp := buffer.NewLinesBuf()
		sty.RenderLineInto(tmp, cell)

		for i := range tmp.Len() {
			if i > 0 {
				t.rowBuf.WriteByte('\n')
			}

			t.rowBuf.Write(tmp.Line(i))
		}

		tmp.Release()

		return
	}

	t.appendAlignedCell(cell, style.CellWidth(cell), colWidth, align, sty, padStyle)
}

// appendAlignedCell appends the aligned, truncated cell to t.rowBuf. Content
// goes through AppendStyledLine and padding through AppendStyledPad, avoiding
// per-cell allocations; selBg styles padding on selected rows.
func (t *Table) appendAlignedCell(cell []byte, cellWidth, colWidth int, align style.Position, sty, selBg style.Style) {
	if cellWidth > colWidth {
		truncated := style.TruncateToWidth(cell, colWidth, !t.cfg.Wrap)
		sty.AppendStyledLine(t.rowBuf, truncated)
		selBg.AppendStyledPad(t.rowBuf, colWidth-style.CellWidth(truncated))

		return
	}

	pad := colWidth - cellWidth
	left := 0

	switch {
	case align >= style.Right:
		left = pad
	case align == style.Center:
		left = pad / 2
	}

	selBg.AppendStyledPad(t.rowBuf, left)
	sty.AppendStyledLine(t.rowBuf, cell)
	selBg.AppendStyledPad(t.rowBuf, pad-left)
}

func (t *Table) numCols() int {
	if len(t.cfg.Headers) > 0 {
		return len(t.cfg.Headers)
	}

	if len(t.rows) > 0 {
		return len(t.rows[0])
	}

	return 0
}

func (t *Table) columnStyle(col int) style.Style {
	if col >= 0 && col < len(t.cfg.ColumnStyles) {
		return t.cfg.ColumnStyles[col]
	}

	return style.NewStyle()
}

func (t *Table) contentWidths(dst []int) {
	clear(dst)

	addContentWidths(dst, t.cfg.Headers)

	for _, row := range t.rows {
		addContentWidths(dst, row)
	}
}

func addContentWidths(dst []int, cells [][]byte) {
	for i := range min(len(dst), len(cells)) {
		dst[i] = max(dst[i], style.CellWidth(cells[i]))
	}
}

// distributeWidths adjusts flexible columns to fit the configured width,
// while leaving fixed widths intact even if they overflow.
func (t *Table) distributeWidths(numCols int) []int {
	if numCols == 0 {
		return nil
	}

	t.colWidths = resizeCache(t.colWidths, numCols)
	t.flexMedians = resizeCache(t.flexMedians, numCols)

	widths, medians := t.colWidths, t.flexMedians
	t.contentWidths(widths)

	var fixedTotal, flexTotal int

	// A zero median marks a fixed column; flexible medians retain the original
	// content width's baseline even after the column is resized.
	for colIdx, contentWidth := range widths {
		if fixed := t.columnStyle(colIdx).GetWidth(); fixed > 0 {
			widths[colIdx] = fixed
			medians[colIdx] = 0
			fixedTotal += fixed
		} else {
			medians[colIdx] = max(contentWidth/2, 1)
			flexTotal += contentWidth
		}
	}

	if t.cfg.Width <= 0 {
		return widths
	}

	available := max(t.cfg.Width-t.totalBorderWidth(numCols), 0)
	flexAvailable := max(available-fixedTotal, 0)

	switch {
	case flexTotal < flexAvailable:
		growFlexColumns(widths, medians, flexAvailable-flexTotal)
	case flexTotal > flexAvailable:
		shrinkFlexColumns(widths, medians, flexAvailable, flexTotal-flexAvailable)
	}

	return widths
}

func (t *Table) totalBorderWidth(numCols int) int {
	if !t.bordered {
		return 0
	}

	// Border glyphs are single-cell by registry invariant (see
	// style.TestBorderPresets_SingleCellGlyphs), so each border rune is exactly
	// one column: left + right + column separators.
	return 2 + numCols - 1
}

func growFlexColumns(widths, medians []int, surplus int) {
	for ; surplus > 0; surplus-- {
		shortest, shortestWidth := -1, 0
		for i, w := range widths {
			if medians[i] > 0 && (shortest < 0 || w < shortestWidth) {
				shortest, shortestWidth = i, w
			}
		}

		if shortest < 0 {
			return
		}

		widths[shortest]++
	}
}

func shrinkFlexColumns(widths, medians []int, available, excess int) {
	// Shrink the widest columns through the half-width threshold, then by
	// positive deviation from the original median, then by width alone.
	for _, phase := range [...]struct {
		minWidth int
		byMedian bool
	}{
		{minWidth: max(available/2, 1)},
		{minWidth: 1, byMedian: true},
		{minWidth: 1},
	} {
		for ; excess > 0; excess-- {
			best, bestScore := -1, 0

			for colIdx, w := range widths {
				if w < phase.minWidth || medians[colIdx] == 0 {
					continue
				}

				score := w
				if phase.byMedian {
					score -= medians[colIdx]
				}

				if score > bestScore {
					best, bestScore = colIdx, score
				}
			}

			if best < 0 {
				break
			}

			widths[best]--
		}
	}
}

// renderBorder writes a horizontal border line. Glyphs
// are single-cell by registry invariant, so each advances one column.
func (t *Table) renderBorder(left, mid, right []byte, colWidths []int) {
	if !t.bordered {
		return
	}

	styledLeft := t.cfg.BorderStyle.RenderLine(left)

	t.rowBuf.Reset()
	t.rowBuf.Write(styledLeft)

	styledMid := t.cfg.BorderStyle.RenderLine(mid)

	for colIdx, colWidth := range colWidths {
		if colIdx > 0 {
			t.rowBuf.Write(styledMid)
		}

		if colWidth > 0 {
			horizBytes := bytes.Repeat(t.cfg.Border.Horizontal, colWidth)
			t.rowBuf.Write(t.cfg.BorderStyle.RenderLine(horizBytes))
		}
	}

	t.rowBuf.Write(t.cfg.BorderStyle.RenderLine(right))
	t.content.WriteLine1(t.rowBuf.Bytes())
}

func cellsEqual(left, right [][]byte) bool {
	if len(left) != len(right) {
		return false
	}

	for idx := range left {
		if !bytes.Equal(left[idx], right[idx]) {
			return false
		}
	}

	return true
}
