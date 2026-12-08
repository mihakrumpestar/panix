package viewport

import (
	"bytes"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
)

const sharedSpacesLen = 512
const scrollbarColWidth = 2

// borderOverhead is the vertical border height (top + bottom). Glyphs are
// single-cell by registry invariant, so each border row is one cell.
const borderOverhead = 2
const mouseWheelDelta = 3

var spaces = bytes.Repeat([]byte(" "), sharedSpacesLen)

// Viewport renders scrollable, optionally bordered content with a scrollbar.
type Viewport struct {
	linesBuf         *buffer.LinesBuf // owned content, pre-wrapped for main viewports
	linesLen         int              // adopted count; main may refill its input before the next adoption
	lineWidths       []int
	width            int
	height           int
	autoHeight       int // latched content height for auto-sized viewports
	yOffset          int
	scrollbar        bool
	scrollbarReserve bool
	main             bool
	bordered         bool
	maxHeight        int
	thumbChar        string
	trackChar        string
	borderStyle      style.Style
	borderGlyphs     style.Border

	// Pre-computed scrollbar cell bytes (built once in WithScrollbar).
	thumbCell []byte
	trackCell []byte

	// Cached horizontal border bytes. Invalidated when contentW, showBar or
	// the border glyphs change. Avoids per-frame RenderLine allocations.
	horizBorderCache    []byte
	horizBorderCacheKey int // innerWidth*2 + showBarInt

	// Pre-computed border bytes. Both sides use the same vertical glyph.
	borderSide []byte
	borderTopL []byte
	borderTopR []byte
	borderBotL []byte
	borderBotR []byte

	// All padded lines stored back to back.
	paddedBuf       []byte
	lineOffsets     []int // byte offset of each line start; len = linesLen+1
	paddedBufCW     int   // contentW paddedBuf was built for; -1 = invalid
	paddedLineCount int   // how many lines are in paddedBuf; for incremental builds
	contentChanged  bool  // padding refresh pending, including the main snapshot

	wideSpaceRow []byte // reusable padding when the content width exceeds the shared block

	// Previous-frame snapshot for diff-based incremental rebuild (main viewport).
	prevPaddedBuf   []byte
	prevLineOffsets []int
	prevContent     buffer.LinesBuf
	prevLineWidths  []int

	// wrappedContentW tracks the wrap width for non-main prefix reuse.
	wrappedContentW int

	cacheValid   bool
	cachedOutput *buffer.LinesBuf
}

type Option func(*Viewport)

func WithWidth(w int) Option {
	return func(m *Viewport) {
		m.width = w
	}
}

func WithHeight(h int) Option {
	return func(m *Viewport) {
		m.height = h
	}
}

func WithScrollbar(thumbChar, trackChar string, thumbColor, trackColor style.Color) Option {
	return func(viewport *Viewport) {
		viewport.scrollbar = true
		viewport.thumbChar = thumbChar
		viewport.trackChar = trackChar
		viewport.setScrollbarColors(thumbColor, trackColor)
	}
}

func WithMain() Option {
	return func(m *Viewport) {
		m.main = true
		m.scrollbarReserve = true
	}
}

func WithScrollbarReserve() Option {
	return func(m *Viewport) {
		m.scrollbarReserve = true
	}
}

func WithBorder(borderColor style.Color) Option {
	return func(m *Viewport) {
		m.bordered = true
		m.borderStyle = style.NewStyle().Foreground(borderColor)
		m.rebuildBorder()
	}
}

// WithBorderGlyphs sets the border glyphs used by WithBorder; the default is
// the rounded preset. Construction only: ApplyTheme is the theme entry point.
func WithBorderGlyphs(glyphs style.Border) Option {
	return func(m *Viewport) {
		m.borderGlyphs = glyphs
		m.rebuildBorder()
	}
}

func WithMaxHeight(h int) Option {
	return func(m *Viewport) {
		m.maxHeight = h
	}
}

func New(opts ...Option) Viewport {
	model := Viewport{
		paddedBufCW:         -1,
		horizBorderCacheKey: -1,
		borderGlyphs:        style.RoundedBorder(),
	}

	for _, opt := range opts {
		opt(&model)
	}

	return model
}

func (m *Viewport) SetWidth(w int) {
	if w != m.width {
		m.width = w
		m.paddedBufCW = -1
		m.invalidatePadding()
	}
}

func (m *Viewport) SetHeight(h int) {
	if h != m.height {
		m.height = h
		m.invalidatePadding()
	}
}

// ApplyTheme applies the themed border glyphs and rebuilds the border and
// scrollbar bytes, invalidating the render cache. It is the single public theme
// entry point; parts the viewport was not constructed with are no-ops.
func (m *Viewport) ApplyTheme(borderColor, thumbColor, trackColor style.Color, border style.Border) {
	m.borderGlyphs = border
	if m.bordered {
		m.borderStyle = style.NewStyle().Foreground(borderColor)
	}

	m.rebuildBorder()

	if m.scrollbar {
		m.setScrollbarColors(thumbColor, trackColor)
	}
}

func (m *Viewport) SetBorderStyle(borderColor style.Color) {
	borderStyle := style.NewStyle().Foreground(borderColor)
	if bytes.Equal(m.borderStyle.RenderLine(nil), borderStyle.RenderLine(nil)) {
		return
	}

	m.borderStyle = borderStyle
	m.rebuildBorder()
}

func (m *Viewport) HasScrollbar() bool {
	return m.scrollbar
}

func (m *Viewport) IsMain() bool {
	return m.main
}

func (m *Viewport) HasScrollbarReserve() bool {
	return m.scrollbarReserve
}

// PendingShrink reports whether an auto-sized viewport currently shows more
// lines than its content needs. Callers poll it to schedule AllowShrink.
func (m *Viewport) PendingShrink() bool {
	return m.autoHeight > m.desiredContentHeight()
}

// AllowShrink releases the latched auto height so the next sync can reduce it.
// Auto-sized viewports grow immediately but hold their height until this is
// called, so live output that briefly adds lines cannot resize the layout.
func (m *Viewport) AllowShrink() {
	m.autoHeight = 0
}

// MaxLineWidth returns the widest visual line, computing widths on demand.
func (m *Viewport) MaxLineWidth() int {
	m.ensureLineWidths()

	maxW := 0

	for idx, lineWidth := range m.lineWidths {
		if lineWidth < 0 {
			lineWidth = style.CellWidth(m.line(idx))
			m.lineWidths[idx] = lineWidth
		}

		if lineWidth > maxW {
			maxW = lineWidth
		}
	}

	return maxW
}

// ViewLine returns the visible line at the given index within the current view.
func (m *Viewport) ViewLine(idx int) []byte {
	contentH := m.contentHeight()

	start := m.yOffset
	if start >= m.linesLen {
		start = 0
	}

	if idx < 0 || idx >= contentH {
		return nil
	}

	lineIdx := start + idx
	if lineIdx < m.linesLen {
		return m.line(lineIdx)
	}

	return nil
}

// SetContentBuf updates the viewport's content. Main viewports take ownership
// of the pre-wrapped input and may release it on a later update. Non-main
// viewports wrap into their own buffer; the caller retains ownership.
func (m *Viewport) SetContentBuf(content *buffer.LinesBuf) error {
	if m.main {
		m.adoptLinesBuf(content, false)

		return nil
	}

	contentW := max(1, m.ContentWidth())
	m.wrapAndAdopt(content, contentW)

	if m.scrollbar && !m.scrollbarReserve && m.linesLen > m.contentHeight() {
		// The second pass narrows the first pass's width, not the padded width.
		m.wrapAndAdopt(content, max(1, contentW-scrollbarColWidth))
	}

	return nil
}

// SyncBuf updates content and dimensions. A positive height is fixed; zero
// auto-sizes up to maxHeight. It preserves the scroll offset where possible
// and follows the bottom in a non-main viewport already there. Input ownership
// follows SetContentBuf.
func (m *Viewport) SyncBuf(content *buffer.LinesBuf, width, height int) error {
	wasAtBottom := !m.main && m.ScrollPercent() == 1
	yOffset := m.yOffset

	m.SetWidth(width)

	prelimH := m.preliminaryHeight(height)
	if prelimH > 0 {
		m.SetHeight(prelimH)
	}

	err := m.SetContentBuf(content)
	if err != nil {
		return err
	}

	m.SetHeight(m.finalHeight(height))

	if wasAtBottom {
		m.GotoBottom()
	} else {
		m.SetYOffset(yOffset)
	}

	return nil
}

func (m *Viewport) TotalLineCount() int {
	return m.linesLen
}

func (m *Viewport) Height() int {
	return m.height
}

func (m *Viewport) Width() int {
	return m.width
}

func (m *Viewport) ContentWidth() int {
	contentWidth := m.innerWidth()

	if m.showsScrollbar(m.contentHeight()) {
		contentWidth -= scrollbarColWidth
	}

	return max(0, contentWidth)
}

func (m *Viewport) ScrollPercent() float64 {
	maxOffset := m.maxYOffset()
	if maxOffset == 0 {
		return 1
	}

	return float64(m.yOffset) / float64(maxOffset)
}

func (m *Viewport) IsBordered() bool {
	return m.bordered
}

func BorderOverhead() int {
	return borderOverhead
}

func ScrollbarColWidth() int {
	return scrollbarColWidth
}

func (m *Viewport) YOffset() int {
	return m.yOffset
}

func (m *Viewport) SetYOffset(offset int) {
	m.setYOffset(max(0, min(offset, m.maxYOffset())))
}

func (m *Viewport) GotoBottom() {
	m.setYOffset(m.maxYOffset())
}

func (m *Viewport) ScrollDown(n int) {
	m.SetYOffset(m.yOffset + n)
}

func (m *Viewport) ScrollUp(n int) {
	m.SetYOffset(m.yOffset - n)
}

func (m *Viewport) PageDown() {
	m.ScrollDown(m.contentHeight())
}

func (m *Viewport) PageUp() {
	m.ScrollUp(m.contentHeight())
}

func (m *Viewport) HalfPageDown() {
	m.ScrollDown(m.contentHeight() / 2)
}

func (m *Viewport) HalfPageUp() {
	m.ScrollUp(m.contentHeight() / 2)
}

func (m *Viewport) AtTop() bool {
	return m.yOffset <= 0
}

func (m *Viewport) AtBottom() bool {
	return m.yOffset >= m.maxYOffset()
}

func (m *Viewport) Update(msg zeroterm.Msg) {
	switch msg := msg.(type) {
	case zeroterm.KeyPressMsg:
		m.handleKeyPress(msg)
	case zeroterm.MouseWheelMsg:
		m.handleMouseWheel(msg)
	}
}

// InvalidateCache forces the next Render() to re-render from scratch.
// Useful for benchmarks that change scroll position without changing content.
func (m *Viewport) InvalidateCache() {
	m.cacheValid = false
}

func (m *Viewport) Render() *buffer.LinesBuf {
	if m.cacheValid {
		return m.cachedOutput
	}

	if m.cachedOutput == nil {
		m.cachedOutput = buffer.NewLinesBuf()
	}

	m.cachedOutput.Reset()
	m.renderViewInto(m.cachedOutput)
	m.cacheValid = true

	return m.cachedOutput
}

func (m *Viewport) innerWidth() int {
	return m.width - m.borderPadding()
}

func (m *Viewport) showsScrollbar(contentH int) bool {
	return m.scrollbar && (m.scrollbarReserve || m.linesLen > contentH)
}

func (m *Viewport) scrollbarInfo(contentH int) (bool, int, int, bool) {
	showBar := m.showsScrollbar(contentH)

	maxScroll := m.linesLen - contentH
	if !showBar || maxScroll <= 0 {
		return showBar, 0, 0, false
	}

	thumb := max(1, contentH*contentH/m.linesLen)
	thumbPos := (contentH - thumb) * m.yOffset / maxScroll

	return true, thumbPos, thumbPos + thumb, true
}

func (m *Viewport) renderViewInto(buf *buffer.LinesBuf) {
	m.ensureLineWidths()

	contentH, contentW := m.contentHeight(), m.innerWidth()
	if contentH == 0 || contentW <= 0 {
		return
	}

	start, end := 0, 0

	if m.linesLen == 0 {
		if !m.main {
			return
		}
	} else {
		if m.yOffset >= m.linesLen {
			m.setYOffset(0)
		}

		start = m.yOffset
		end = min(start+contentH, m.linesLen)
	}

	showBar, thumbPos, thumbEnd, hasBar := m.scrollbarInfo(contentH)

	if showBar {
		contentW -= scrollbarColWidth
	}

	m.ensurePaddedCache(contentW)

	if !m.bordered && !showBar && end == start+contentH {
		buf.WritePaddedView(m.paddedBuf, m.lineOffsets, start, end)

		return
	}

	m.renderRows(buf, start, end, contentW, contentH, showBar, thumbPos, thumbEnd, hasBar)
}

// ensureBufSizes pre-allocates paddedBuf and lineOffsets capacity,
// accounting for existing content when doing incremental builds.
func (m *Viewport) ensureBufSizes(contentW int) {
	remaining := m.linesLen - m.paddedLineCount

	est := len(m.paddedBuf) + (contentW+1)*remaining + 1
	if cap(m.paddedBuf) < est {
		// Over-allocate by 50% to absorb incremental growth without
		// re-allocating every frame when content is appended.
		growEst := est + est/2
		newBuf := make([]byte, len(m.paddedBuf), growEst)
		copy(newBuf, m.paddedBuf)
		m.paddedBuf = newBuf
	}

	offsetLen := m.linesLen + 1
	if cap(m.lineOffsets) < offsetLen {
		oldOffsets := m.lineOffsets
		newCap := offsetLen + offsetLen/2
		m.lineOffsets = make([]int, offsetLen, newCap)
		copy(m.lineOffsets, oldOffsets)
	} else {
		m.lineOffsets = m.lineOffsets[:offsetLen]
	}
}

// padLines builds or extends the padded-line buffer from paddedLineCount. The
// main viewport diffs against the previous frame and bulk-copies unchanged
// lines.
func (m *Viewport) padLines(contentW int) {
	useBulkCopy := m.main && m.prevPaddedBuf != nil && m.prevContent.Len() > 0 && m.paddedBufCW == contentW

	for idx := m.paddedLineCount; idx < m.linesLen; idx++ {
		m.lineOffsets[idx] = len(m.paddedBuf)

		if useBulkCopy && m.tryBulkCopyLine(idx) {
			continue
		}

		m.padNewLine(idx, contentW)
	}

	m.lineOffsets[m.linesLen] = len(m.paddedBuf)
	m.paddedLineCount = m.linesLen
}

// tryBulkCopyLine attempts to bulk-copy an unchanged line from the previous
// frame's padded buffer, carrying over the cached width. Returns true if
// the line was identical and bulk-copied.
func (m *Viewport) tryBulkCopyLine(idx int) bool {
	if idx >= m.prevContent.Len() || !bytes.Equal(m.line(idx), m.prevContent.Line(idx)) {
		return false
	}

	m.paddedBuf = append(m.paddedBuf, m.prevPaddedBuf[m.prevLineOffsets[idx]:m.prevLineOffsets[idx+1]]...)

	// Carry over cached width from previous frame for unchanged lines.
	if idx < len(m.prevLineWidths) && m.prevLineWidths[idx] >= 0 {
		m.lineWidths[idx] = m.prevLineWidths[idx]
	}

	return true
}

// padNewLine computes the width for a new or changed line and appends it
// with right-padding to fill contentW.
func (m *Viewport) padNewLine(idx int, contentW int) {
	line := m.line(idx)

	lineWidth := m.lineWidths[idx]
	if lineWidth < 0 {
		lineWidth = style.CellWidth(line)
		m.lineWidths[idx] = lineWidth
	}

	m.paddedBuf = append(m.paddedBuf, line...)

	if lineWidth < contentW {
		padding := m.spaceRow(contentW)
		m.paddedBuf = append(m.paddedBuf, padding[:contentW-lineWidth]...)
	}
}

func (m *Viewport) spaceRow(width int) []byte {
	if width <= len(spaces) {
		return spaces[:width]
	}

	if width > len(m.wideSpaceRow) {
		m.wideSpaceRow = bytes.Repeat(spaces[:1], width)
	}

	return m.wideSpaceRow[:width]
}

func (m *Viewport) invalidatePadding() {
	m.InvalidateCache()
	m.contentChanged = true
}

// ensurePaddedCache builds or extends the padded lines for contentW.
func (m *Viewport) ensurePaddedCache(contentW int) {
	// Empty views render fill rows without replacing the prior content snapshot.
	if m.linesLen == 0 || (!m.contentChanged && m.paddedBufCW == contentW) {
		return
	}

	if m.paddedBufCW != contentW {
		m.truncatePadding(0)
	}

	m.ensureBufSizes(contentW)
	m.padLines(contentW)
	m.paddedBufCW = contentW
	m.contentChanged = false

	if m.main {
		m.prevContent.CopyFrom(m.linesBuf)
	}
}

func (m *Viewport) scrollbarCell(showBar, hasBar, inThumb bool) []byte {
	switch {
	case !showBar:
		return nil
	case !hasBar:
		return spaces[:scrollbarColWidth]
	case inThumb:
		return m.thumbCell
	default:
		return m.trackCell
	}
}

func (m *Viewport) renderRows(
	buf *buffer.LinesBuf,
	start, end, contentW, contentH int,
	showBar bool,
	thumbPos, thumbEnd int,
	hasBar bool,
) {
	var horizontal []byte
	if m.bordered {
		horizontal = m.horizontalBorder(showBar)
		buf.WriteLine3(m.borderTopL, horizontal, m.borderTopR)
	}

	for row := range contentH {
		var line []byte
		if idx := start + row; idx < end {
			line = m.paddedBuf[m.lineOffsets[idx]:m.lineOffsets[idx+1]]
		} else {
			line = m.spaceRow(contentW)
		}

		cell := m.scrollbarCell(showBar, hasBar, row >= thumbPos && row < thumbEnd)
		if m.bordered {
			buf.WriteLine3(m.borderSide, line, cell)
			buf.AppendToLine(m.borderSide)
		} else {
			buf.WriteLine2(line, cell)
		}
	}

	if m.bordered {
		buf.WriteLine3(m.borderBotL, horizontal, m.borderBotR)
	}
}

// horizontalBorder returns the cached styled horizontal border. Border glyphs
// are single-cell by registry invariant (see
// style.TestBorderPresets_SingleCellGlyphs), so horizLen counts cells directly.
func (m *Viewport) horizontalBorder(showBar bool) []byte {
	horizLen := m.innerWidth()

	key := horizLen * 2
	if showBar {
		key++
	}

	if m.horizBorderCacheKey != key {
		m.horizBorderCache = m.borderStyle.RenderLine(bytes.Repeat(m.borderGlyphs.Horizontal, horizLen))
		m.horizBorderCacheKey = key
	}

	return m.horizBorderCache
}

func (m *Viewport) borderPadding() int {
	if m.bordered {
		return borderOverhead
	}

	return 0
}

func (m *Viewport) contentHeight() int {
	return max(0, m.height-m.borderPadding())
}

func (m *Viewport) maxYOffset() int {
	return max(m.linesLen-m.contentHeight(), 0)
}

func (m *Viewport) setYOffset(offset int) {
	if offset != m.yOffset {
		m.yOffset = offset
		m.InvalidateCache()
	}
}

func (m *Viewport) wrapAndAdopt(content *buffer.LinesBuf, contentW int) {
	sameWrapWidth := m.wrappedContentW == contentW
	m.wrappedContentW = contentW

	// Pre-size the wrap buffer to avoid incremental growth.
	total := 0
	for i := range content.Len() {
		total += len(content.Line(i))
	}

	wrapped := buffer.NewLinesBuf(total)
	style.WrapBuf(wrapped, content, contentW, "")
	m.adoptLinesBuf(wrapped, sameWrapWidth)
}

func (m *Viewport) handleKeyPress(msg zeroterm.KeyPressMsg) {
	switch msg.String() {
	case "down", "j":
		m.ScrollDown(1)
	case "up", "k":
		m.ScrollUp(1)
	case "pgdown":
		m.PageDown()
	case "pgup":
		m.PageUp()
	case "halfpageup":
		m.HalfPageUp()
	case "halfpagedown":
		m.HalfPageDown()
	}
}

func (m *Viewport) handleMouseWheel(msg zeroterm.MouseWheelMsg) {
	switch msg.Button {
	case zeroterm.MouseWheelUp:
		m.ScrollUp(mouseWheelDelta)
	case zeroterm.MouseWheelDown:
		m.ScrollDown(mouseWheelDelta)
	}
}

func (m *Viewport) preliminaryHeight(height int) int {
	if height > 0 {
		return height
	}

	if m.maxHeight > 0 {
		return m.maxHeight + m.borderPadding()
	}

	return 0
}

func (m *Viewport) finalHeight(height int) int {
	if height > 0 {
		m.autoHeight = 0

		return height
	}

	m.autoHeight = max(m.autoHeight, m.desiredContentHeight())

	return max(1, m.autoHeight+m.borderPadding())
}

// desiredContentHeight is the content height an auto-sized viewport needs for
// its current lines, capped by maxHeight.
func (m *Viewport) desiredContentHeight() int {
	contentH := max(1, m.linesLen)
	if m.maxHeight > 0 && contentH > m.maxHeight {
		contentH = m.maxHeight
	}

	return contentH
}

// line returns the i-th line from the owned linesBuf.
// Inlined by the compiler: two array lookups + one slice op.
func (m *Viewport) line(i int) []byte {
	return m.linesBuf.Line(i)
}

// matchingWrappedPrefix compares padded-cache candidates before releasing the
// old wrapped buffer. Re-pad the last three old rows for carriage-return edits.
func (m *Viewport) matchingWrappedPrefix(buf *buffer.LinesBuf) int {
	const repadMargin = 3

	limit := max(0, m.linesLen-repadMargin)
	for idx := range limit {
		if !bytes.Equal(m.line(idx), buf.Line(idx)) {
			return idx
		}
	}

	return limit
}

func (m *Viewport) truncatePadding(retained int) {
	end := 0
	if retained > 0 {
		end = m.lineOffsets[retained]
	}

	m.paddedBuf = m.paddedBuf[:end]
	m.paddedLineCount = retained
}

// adoptLinesBuf takes ownership of buf and releases the previous one.
func (m *Viewport) adoptLinesBuf(buf *buffer.LinesBuf, sameWrapWidth bool) {
	newLen := buf.Len()
	retained := 0
	growWidths := false

	switch {
	case m.main:
		m.prevPaddedBuf = append(m.prevPaddedBuf[:0], m.paddedBuf...)
		m.prevLineOffsets = append(m.prevLineOffsets[:0], m.lineOffsets...)
		m.prevLineWidths = append(m.prevLineWidths[:0], m.lineWidths...)

		if buf == nil {
			m.truncatePadding(0)
			m.resetLineWidths(false)
		}

		// Len is nil-safe. Reject nil main input before releasing the old buffer.
		_ = *buf
	case sameWrapWidth && m.linesLen > 0 && m.paddedLineCount == m.linesLen && newLen >= m.linesLen:
		retained = m.matchingWrappedPrefix(buf)
		growWidths = true
	}

	m.truncatePadding(retained)

	// Do not return the buffer to the pool if it is still the viewport's input.
	if m.linesBuf != buf {
		m.releaseLinesBuf()
	}

	m.linesBuf = buf
	m.linesLen = newLen
	m.invalidatePadding()
	m.resetLineWidths(growWidths)
	m.SetYOffset(m.yOffset)
}

func (m *Viewport) ensureLineWidths() {
	if m.lineWidths == nil && m.linesLen > 0 {
		m.lineWidths = make([]int, m.linesLen)
		markWidthsUnknown(m.lineWidths)
	}
}

// resetLineWidths invalidates reused storage in full. Growth for an eligible
// padded prefix carries over widths for its matched rows only.
func (m *Viewport) resetLineWidths(growForPrefix bool) {
	if m.lineWidths == nil {
		return
	}

	preserved := 0

	switch {
	case cap(m.lineWidths) >= m.linesLen:
		m.lineWidths = m.lineWidths[:m.linesLen]
	case growForPrefix:
		oldWidths := m.lineWidths
		m.lineWidths = make([]int, m.linesLen)
		preserved = m.paddedLineCount
		copy(m.lineWidths[:preserved], oldWidths)
	default:
		m.lineWidths = nil
	}

	markWidthsUnknown(m.lineWidths[preserved:])
}

func markWidthsUnknown(widths []int) {
	for i := range widths {
		widths[i] = -1
	}
}

// releaseLinesBuf releases the owned buffer if any.
func (m *Viewport) releaseLinesBuf() {
	if m.linesBuf != nil {
		m.linesBuf.Release()
		m.linesBuf = nil
	}

	m.linesLen = 0
}

func (m *Viewport) rebuildBorder() {
	if m.bordered {
		m.borderSide = m.borderStyle.RenderLine(m.borderGlyphs.Vertical)
		m.borderTopL = m.borderStyle.RenderLine(m.borderGlyphs.TopLeft)
		m.borderTopR = m.borderStyle.RenderLine(m.borderGlyphs.TopRight)
		m.borderBotL = m.borderStyle.RenderLine(m.borderGlyphs.BottomLeft)
		m.borderBotR = m.borderStyle.RenderLine(m.borderGlyphs.BottomRight)
	}

	m.horizBorderCacheKey = -1
	m.InvalidateCache()
}

func styledScrollbarCell(glyph string, color style.Color) []byte {
	cell := style.NewStyle().Foreground(color).RenderLine([]byte(glyph))
	if len(cell) > 0 {
		cell = append([]byte(" "), cell...)
	}

	return cell
}

// setScrollbarColors rebuilds the pre-rendered scrollbar cell bytes and
// invalidates the render cache.
func (m *Viewport) setScrollbarColors(thumbColor, trackColor style.Color) {
	m.thumbCell = styledScrollbarCell(m.thumbChar, thumbColor)
	m.trackCell = styledScrollbarCell(m.trackChar, trackColor)
	m.InvalidateCache()
}
