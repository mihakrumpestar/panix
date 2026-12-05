package style

import (
	"bytes"
	"slices"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

// Style defines terminal styling properties: colors, bold, width, padding,
// borders, and alignment. Like lipgloss v2, Width includes borders and
// padding (the total rendered block width). All setter methods return a copy
// and do not mutate the receiver.
type Style struct {
	fgPrefix  []byte
	bgPrefix  []byte
	bold      bool
	faint     bool
	width     int
	maxWidth  int
	ellipsis  bool
	align     Position
	padTop    int
	padRight  int
	padBottom int
	padLeft   int

	border       Border
	borderFg     []byte
	hasBorder    bool
	borderTop    bool
	borderRight  bool
	borderBottom bool
	borderLeft   bool

	fgColor Color
	bgColor Color

	prefix []byte
}

func NewStyle() Style {
	return Style{}
}

// GetAlign returns the alignment position.
func (s Style) GetAlign() Position {
	return s.align
}

// Foreground sets the text foreground color. Returns a copy.
func (s Style) Foreground(c Color) Style {
	s.fgPrefix = colorToFgPrefix(c)
	s.fgColor = c
	s.prefix = s.computePrefix()

	return s
}

// Background sets the text background color. Returns a copy.
func (s Style) Background(c Color) Style {
	s.bgPrefix = colorToBgPrefix(c)
	s.bgColor = c
	s.prefix = s.computePrefix()

	return s
}

// Bold sets bold text rendering. Returns a copy.
func (s Style) Bold(v bool) Style {
	s.bold = v
	s.prefix = s.computePrefix()

	return s
}

// Faint sets faint (dimmed) text rendering. Returns a copy. Used e.g. to dim
// app content behind a focused modal while keeping it visible.
func (s Style) Faint(v bool) Style {
	s.faint = v
	s.prefix = s.computePrefix()

	return s
}

// Width sets the total block width including borders and padding (lipgloss v2
// semantics). Shorter content lines are padded to fill; longer lines are not
// wrapped (use MaxWidth for truncation). Width = content + padding + borders.
// Returns a copy.
func (s Style) Width(w int) Style {
	s.width = w

	return s
}

// MaxWidth sets the maximum allowed output width. Any rendered line exceeding
// MaxWidth is truncated. When MaxWidth < Width, MaxWidth takes precedence:
// the effective block width is capped to MaxWidth so that borders, padding,
// and content all fit within the limit. Returns a copy.
func (s Style) MaxWidth(w int) Style {
	s.maxWidth = w

	return s
}

// TruncateEllipsis appends ".." to lines that are truncated due to MaxWidth,
// so overflowing content is visually distinguishable. The ellipsis replaces
// the last 2 cells of the truncated line. Returns a copy.
func (s Style) TruncateEllipsis(v bool) Style {
	s.ellipsis = v

	return s
}

// Align sets horizontal text alignment within the block (Left, Center, Right).
// Returns a copy.
func (s Style) Align(p Position) Style {
	s.align = p

	return s
}

// Padding sets uniform vertical and horizontal padding (in cells). Padding is
// clamped to [0, maxPaddingCells] so the pre-rendered pad buffer can never be
// indexed out of bounds. Padding is included in the block Width. Returns a copy.
func (s Style) Padding(vertical, horizontal int) Style {
	vertical = clampPadding(vertical)
	horizontal = clampPadding(horizontal)
	s.padTop = vertical
	s.padBottom = vertical
	s.padLeft = horizontal
	s.padRight = horizontal

	return s
}

// PaddingTop sets top padding, clamped to [0, maxPaddingCells]. Returns a copy.
func (s Style) PaddingTop(v int) Style {
	s.padTop = clampPadding(v)

	return s
}

// PaddingRight sets right padding, clamped to [0, maxPaddingCells]. Returns a copy.
func (s Style) PaddingRight(v int) Style {
	s.padRight = clampPadding(v)

	return s
}

// PaddingBottom sets bottom padding, clamped to [0, maxPaddingCells]. Returns a copy.
func (s Style) PaddingBottom(v int) Style {
	s.padBottom = clampPadding(v)

	return s
}

// PaddingLeft sets left padding, clamped to [0, maxPaddingCells]. Returns a copy.
func (s Style) PaddingLeft(v int) Style {
	s.padLeft = clampPadding(v)

	return s
}

// Border sets the border style and which sides to draw. With no sides
// argument, all four sides are drawn. With 4 bools: top, right, bottom, left.
// When Width is not set, the width is auto-derived from the widest content
// line plus padding and borders. Returns a copy.
//

func (s Style) Border(b Border, sides ...bool) Style {
	s.border = b
	s.hasBorder = true

	if len(sides) == 4 { //nolint:mnd // four sides in clockwise order
		s.borderTop = sides[0]
		s.borderRight = sides[1]
		s.borderBottom = sides[2]
		s.borderLeft = sides[3]
	} else {
		s.borderTop = true
		s.borderRight = true
		s.borderBottom = true
		s.borderLeft = true
	}

	return s
}

// BorderForeground sets the foreground color for all border edges. Returns a copy.
func (s Style) BorderForeground(c Color) Style {
	s.borderFg = colorToFgPrefix(c)

	return s
}

// BorderTopForeground sets the foreground color for the top border edge. Returns a copy.
func (s Style) BorderTopForeground(c Color) Style {
	s.border.topFg = colorToFgPrefix(c)

	return s
}

// BorderRightForeground sets the foreground color for the right border edge. Returns a copy.
func (s Style) BorderRightForeground(c Color) Style {
	s.border.rightFg = colorToFgPrefix(c)

	return s
}

// BorderBottomForeground sets the foreground color for the bottom border edge. Returns a copy.
func (s Style) BorderBottomForeground(c Color) Style {
	s.border.bottomFg = colorToFgPrefix(c)

	return s
}

// BorderLeftForeground sets the foreground color for the left border edge. Returns a copy.
func (s Style) BorderLeftForeground(c Color) Style {
	s.border.leftFg = colorToFgPrefix(c)

	return s
}

// GetForeground returns the foreground color, or nil if unset.
func (s Style) GetForeground() Color { return s.fgColor }

func (s Style) GetBackground() Color { return s.bgColor }

// BorderSides tells which border sides a style draws.
type BorderSides struct {
	Top    bool
	Right  bool
	Bottom bool
	Left   bool
}

// GetBorder returns the border glyphs and which sides are drawn. When no
// border is set the glyphs are empty and no side is drawn.
func (s Style) GetBorder() (Border, BorderSides) {
	return s.border, BorderSides{
		Top:    s.borderTop,
		Right:  s.borderRight,
		Bottom: s.borderBottom,
		Left:   s.borderLeft,
	}
}

// GetWidth returns the explicit width set on the style, or 0 if none.
func (s Style) GetWidth() int { return s.width }

// Bytes returns the ANSI escape sequence for this style's color/bold
// attributes, without applying any layout.
func (s Style) Bytes() []byte {
	buf := s.prefix

	if len(buf) > 0 {
		buf = append(buf, ansiReset...)
	}

	return buf
}

// RenderIntoBuf renders content through the full style pipeline into dst. The
// color-only path avoids a [][]byte allocation; call Reset on dst to overwrite.
func (s Style) RenderIntoBuf(dst *buffer.LinesBuf, content *buffer.LinesBuf) {
	if content.Len() == 0 && !s.hasBorder && s.padTop == 0 && s.padBottom == 0 && s.width == 0 {
		return
	}

	if s.hasLayoutProperties() {
		s.writeLayout(dst, content.Lines())

		return
	}

	if len(s.prefix) == 0 {
		for i := range content.Len() {
			dst.WriteLine1(content.Line(i))
		}

		return
	}

	for i := range content.Len() {
		writeStyledRow(dst, content.Line(i), s.prefix, false)
	}
}

// RenderLine renders a single line through the full style pipeline
// (padding, alignment, borders, color) and returns the first result line.
// For the common color-only case, avoids the [][]byte allocation.
func (s Style) RenderLine(line []byte) []byte {
	if s.hasLayoutProperties() {
		lines := s.applyLayout([][]byte{line})
		if len(lines) == 0 {
			return nil
		}

		line = lines[0]
	}

	prefix := s.prefix
	if len(prefix) == 0 {
		return line
	}

	idx := bytes.Index(line, ansiReset)
	size := len(prefix) + len(line) + len(ansiReset)

	if idx >= 0 {
		size += (1 + bytes.Count(line[idx+len(ansiReset):], ansiReset)) * len(prefix)
	}

	buf := make([]byte, 0, size)
	buf = append(buf, prefix...)

	if idx < 0 {
		return append(append(buf, line...), ansiReset...)
	}

	sink := resetReplaySink{bytes: buf}
	sink.replay(line, prefix, idx)

	return append(sink.bytes, ansiReset...)
}

// AppendStyledLine is the zero-allocation form of writing s.RenderLine(cell) for
// a style without layout properties. The prefix is re-emitted after every ANSI
// reset in cell so styling persists across pre-styled content.
func (s Style) AppendStyledLine(buf *buffer.LineBuf, cell []byte) {
	prefix := s.prefix

	if len(prefix) == 0 {
		buf.Write(cell)
		buf.Write(ansiReset)

		return
	}

	buf.Write(prefix)

	if idx := bytes.Index(cell, ansiReset); idx >= 0 {
		sink := resetReplaySink{line: buf}
		sink.replay(cell, prefix, idx)
	} else {
		buf.Write(cell)
	}

	buf.Write(ansiReset)
}

// AppendStyledPad appends n space bytes styled with the receiver's
// color/bold attributes directly into buf. This is the zero-allocation
// equivalent of buf.Write(s.RenderLine(spaces[:n])...).
func (s Style) AppendStyledPad(buf *buffer.LineBuf, n int) {
	if n <= 0 {
		return
	}

	pad := prerenderedPadding[:min(n, len(prerenderedPadding))]

	s.AppendStyledLine(buf, pad)
}

// RenderLineInto renders a single line through the full style pipeline and
// writes the result into dst. For the common no-layout case (color-only),
// this is zero-allocation: it writes prefix+line+reset directly.
func (s Style) RenderLineInto(dst *buffer.LinesBuf, line []byte) {
	if s.hasLayoutProperties() {
		s.writeLayout(dst, [][]byte{line})

		return
	}

	writeStyledRow(dst, line, s.prefix, true)
}

// RenderAppend appends content with the style's colors and bold to the current
// line of dst, ignoring layout properties. The prefix is re-emitted after every
// ANSI reset in content so styling persists across pre-styled cells.
func (s Style) RenderAppend(dst *buffer.LinesBuf, content []byte) {
	if dst.Len() == 0 {
		s.RenderLineInto(dst, content)

		return
	}

	prefix := s.prefix
	if len(prefix) == 0 {
		dst.AppendToLine(content, ansiReset)

		return
	}

	idx := bytes.Index(content, ansiReset)
	if idx < 0 {
		dst.AppendToLine(prefix, content, ansiReset)

		return
	}

	dst.AppendToLine(prefix)
	sink := resetReplaySink{lines: dst}
	sink.replay(content, prefix, idx)
	dst.AppendToLine(ansiReset)
}

func (s Style) writeLayout(dst *buffer.LinesBuf, content [][]byte) {
	for _, line := range s.applyLayout(content) {
		writeStyledRow(dst, line, s.prefix, false)
	}
}

func writeStyledRow(dst *buffer.LinesBuf, line, prefix []byte, closeAfterReplay bool) {
	if len(prefix) == 0 {
		dst.WriteLine2(line, ansiReset)

		return
	}

	idx := bytes.Index(line, ansiReset)
	if idx < 0 {
		dst.WriteLine3(prefix, line, ansiReset)

		return
	}

	// The multi-row writers replay the prefix without a closing reset in
	// this path. RenderLineInto and RenderAppend close the style explicitly.
	dst.WriteLine1(prefix)
	sink := resetReplaySink{lines: dst}
	sink.replay(line, prefix, idx)

	if closeAfterReplay {
		dst.AppendToLine(ansiReset)
	}
}

// applyLayout applies padding, alignment, borders, and width constraints.
func (s Style) applyLayout(content [][]byte) [][]byte {
	borderWidth := s.borderCharWidth()
	s.width = s.layoutWidth(content, borderWidth)
	content = s.padRows(content)

	targetWidth := s.width - borderWidth
	if targetWidth <= 0 && s.maxWidth > 0 {
		targetWidth = s.maxWidth - borderWidth
	}

	if targetWidth > 0 {
		for i, line := range content {
			content[i] = alignLine(line, targetWidth, s.align, s.ellipsis)
		}
	}

	if s.hasBorder {
		content = s.applyBorder(content)
	}

	return content
}

// hasLayoutProperties reports whether any layout properties are set.
func (s Style) hasLayoutProperties() bool {
	return s.width > 0 || s.maxWidth > 0 || s.hasBorder ||
		s.padTop > 0 || s.padRight > 0 || s.padBottom > 0 || s.padLeft > 0
}

// maxPaddingCells is the largest padding the renderer accepts on one side. The
// pre-rendered space buffer is this size; padding values are clamped to it so any
// caller (including a malformed theme) can never panic on a slice bound.
const maxPaddingCells = 1000

var prerenderedPadding = slices.Repeat([]byte(" "), maxPaddingCells)

// clampPadding confines a padding value to the pre-rendered buffer range.
func clampPadding(n int) int {
	return max(min(n, maxPaddingCells), 0)
}

// PaddingBytes returns a slice of n space bytes for padding.
// The returned slice shares a static buffer; do not modify it.
func PaddingBytes(n int) []byte {
	return prerenderedPadding[:clampPadding(n)]
}

func (s Style) padRows(content [][]byte) [][]byte {
	if s.padLeft > 0 || s.padRight > 0 {
		for i, line := range content {
			content[i] = padLine(line, s.padLeft, s.padRight)
		}
	}

	if s.padTop == 0 && s.padBottom == 0 {
		return content
	}

	width := s.width
	if width == 0 {
		width = s.padLeft + s.padRight
	}

	blank := PaddingBytes(width)
	contentEnd := s.padTop + len(content)
	result := make([][]byte, contentEnd+s.padBottom)
	copy(result[s.padTop:], content)

	for i := range s.padTop {
		result[i] = blank
	}

	for i := range s.padBottom {
		result[contentEnd+i] = blank
	}

	return result
}

// borderCharWidth returns the number of border character columns (left + right).
// Border glyphs are single-cell by registry invariant (see
// TestBorderPresets_SingleCellGlyphs), so each drawn side is one column.
func (s Style) borderCharWidth() int {
	if !s.hasBorder {
		return 0
	}

	borderWidth := 0
	if s.borderLeft {
		borderWidth++
	}

	if s.borderRight {
		borderWidth++
	}

	return borderWidth
}

func alignLine(line []byte, targetWidth int, align Position, ellipsis bool) []byte {
	lineWidth := CellWidth(line)
	if lineWidth >= targetWidth {
		if lineWidth == targetWidth {
			return line
		}

		return TruncateToWidth(line, targetWidth, ellipsis)
	}

	pad := targetWidth - lineWidth

	switch {
	case align == Center:
		left := pad / 2

		return padLine(line, left, pad-left)
	case align >= Right:
		return padLine(line, pad, 0)
	default:
		return padLine(line, 0, pad)
	}
}

func padLine(line []byte, left, right int) []byte {
	out := make([]byte, left+len(line)+right)
	off := copy(out, PaddingBytes(left))
	off += copy(out[off:], line)
	copy(out[off:], PaddingBytes(right))

	return out
}

// layoutWidth derives an unset border width from the widest content row.
func (s Style) layoutWidth(content [][]byte, borderWidth int) int {
	width := s.width
	if s.hasBorder && width == 0 {
		widest := 0
		for _, line := range content {
			widest = max(widest, CellWidth(line))
		}

		if widest > 0 {
			width = max(widest+s.padLeft+s.padRight+borderWidth, 0)
		}
	}

	if s.maxWidth > 0 {
		return min(width, s.maxWidth)
	}

	return width
}

// resetReplaySink writes directly into one of the three render destinations.
// The caller chooses any opening prefix and closing reset for its output.
type resetReplaySink struct {
	bytes []byte
	line  *buffer.LineBuf
	lines *buffer.LinesBuf
}

func (s *resetReplaySink) replay(content, prefix []byte, idx int) {
	for idx >= 0 {
		end := idx + len(ansiReset)
		s.write(content[:end])
		s.write(prefix)

		content = content[end:]
		if len(content) == 0 {
			return
		}

		idx = bytes.Index(content, ansiReset)
	}

	s.write(content)
}

func (s *resetReplaySink) write(chunk []byte) {
	switch {
	case s.line != nil:
		s.line.Write(chunk)
	case s.lines != nil:
		s.lines.AppendToLine(chunk)
	default:
		s.bytes = append(s.bytes, chunk...)
	}
}

func (s Style) computePrefix() []byte {
	var bold, faint []byte
	if s.bold {
		bold = ansiBold
	}

	if s.faint {
		faint = ansiFaint
	}

	size := len(s.fgPrefix) + len(s.bgPrefix) + len(bold) + len(faint)
	if size == 0 {
		return nil
	}

	buf := make([]byte, 0, size)
	buf = append(buf, s.fgPrefix...)
	buf = append(buf, s.bgPrefix...)
	buf = append(buf, bold...)

	return append(buf, faint...)
}

// applyBorder wraps each line with vertical border runes and adds
// horizontal border lines at the top and/or bottom.
func (s Style) applyBorder(lines [][]byte) [][]byte {
	if len(lines) == 0 {
		return lines
	}

	topFg, rightFg, bottomFg, leftFg, reset := s.borderColors()

	resultCap := len(lines)
	if s.borderTop {
		resultCap++
	}

	if s.borderBottom {
		resultCap++
	}

	result := make([][]byte, 0, resultCap)

	if s.borderTop {
		topBorder := s.buildHorizontalBorder(s.border.TopLeft, s.border.Horizontal, s.border.TopRight, topFg, reset)
		result = append(result, topBorder)
	}

	for _, line := range lines {
		result = append(result, s.wrapBorderLine(line, leftFg, rightFg, reset))
	}

	if s.borderBottom {
		bottomBorder := s.buildHorizontalBorder(s.border.BottomLeft, s.border.Horizontal, s.border.BottomRight, bottomFg, reset)
		result = append(result, bottomBorder)
	}

	return result
}

// borderColors resolves the per-side border foreground colors and reset sequence.
func (s Style) borderColors() ([]byte, []byte, []byte, []byte, []byte) {
	fallback := borderColor(s.borderFg, s.fgPrefix)
	topFg := borderColor(s.border.topFg, fallback)
	rightFg := borderColor(s.border.rightFg, fallback)
	bottomFg := borderColor(s.border.bottomFg, fallback)
	leftFg := borderColor(s.border.leftFg, fallback)

	var reset []byte
	if len(topFg) > 0 || len(rightFg) > 0 || len(bottomFg) > 0 || len(leftFg) > 0 {
		reset = ansiReset
	}

	return topFg, rightFg, bottomFg, leftFg, reset
}

func borderColor(color, fallback []byte) []byte {
	if len(color) == 0 {
		return fallback
	}

	return color
}

// wrapBorderLine wraps a content line with left/right vertical borders.
func (s Style) wrapBorderLine(line, leftFg, rightFg, reset []byte) []byte {
	size := len(line)
	glyph := s.border.Vertical

	if s.borderLeft {
		size += len(leftFg) + len(glyph) + len(reset)
	}

	if s.borderRight {
		size += len(rightFg) + len(glyph) + len(reset)
	}

	buf := make([]byte, 0, size)
	if s.borderLeft {
		buf = append(buf, leftFg...)
		buf = append(buf, glyph...)
		buf = append(buf, reset...)
	}

	buf = append(buf, line...)
	if s.borderRight {
		buf = append(buf, rightFg...)
		buf = append(buf, glyph...)
		buf = append(buf, reset...)
	}

	return buf
}

// buildHorizontalBorder renders a top or bottom border line: corner + fill + corner.
// The fill width is s.width minus the left and right border rune cells. Border
// glyphs are single-cell by registry invariant (see
// TestBorderPresets_SingleCellGlyphs), so the rune cell counts are exact.
func (s Style) buildHorizontalBorder(left, mid, right, borderFg, reset []byte) []byte {
	width := max(s.width, 0) - s.borderCharWidth()

	size := len(borderFg) + len(left) + len(mid)*width + len(right) + len(reset)
	buf := make([]byte, size)
	off := 0

	off += copy(buf[off:], borderFg)
	off += copy(buf[off:], left)

	for range width {
		off += copy(buf[off:], mid)
	}

	off += copy(buf[off:], right)
	copy(buf[off:], reset)

	return buf
}

// TruncateToWidth truncates line to at most maxW cells, preserving ANSI escapes.
// With ellipsis, ".." replaces the last 2 cells. Widths come from scanGlyph, the
// same shared scanner CellWidth, wrapping and splicing use, so wide and measured
// glyph sequences are measured consistently.
func TruncateToWidth(line []byte, maxW int, ellipsis bool) []byte {
	if maxW <= 0 {
		return nil
	}

	pos, needsTruncation := scanTruncationPoint(line, maxW)

	if !needsTruncation {
		return line
	}

	// Content exceeds maxW; truncate.
	if ellipsis && maxW > 2 {
		truncated := TruncateToWidth(line, maxW-2, false)
		buf := make([]byte, len(truncated)+2)
		off := copy(buf, truncated)
		copy(buf[off:], "..")

		return buf
	}

	return line[:pos]
}

// scanTruncationPoint scans str and returns the byte position where content
// would exceed maxW, plus whether truncation is needed.
func scanTruncationPoint(line []byte, maxW int) (int, bool) {
	width := 0
	pos := 0

	for pos < len(line) {
		char := line[pos]

		if char == '\x1b' {
			pos = SkipANSI(line, pos)

			continue
		}

		size, glyphWidth := scanGlyph(line, pos)

		if width+glyphWidth > maxW {
			return pos, true
		}

		width += glyphWidth
		pos += size
	}

	return pos, false
}
