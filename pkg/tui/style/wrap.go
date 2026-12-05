package style

import (
	"sync"
	"unicode/utf8"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

const wrapTabWidth = 4

// WrapBuf wraps lines from a LinesBuf to the given cell width, preserving ANSI
// escape sequences and inserting newlines at word boundaries. Output is
// written into dst. Uses Line(i) for zero-alloc access on the input.
func WrapBuf(dst *buffer.LinesBuf, content *buffer.LinesBuf, limit int, breakpoints string) {
	dst.Reset()

	contentLen := content.Len()

	if limit < 1 || contentLen == 0 {
		for range contentLen {
			dst.EmptyLine()
		}

		return
	}

	if contentLen == 1 {
		line := content.Line(0)
		if len(line) <= limit {
			dst.WriteLine(line)

			return
		}
	}

	hasBreakpoints := breakpoints != ""

	wrappedState := wrapStatePool.Get().(*wrapState) //nolint:forcetypeassert // pool only contains wrapState pointers

	wrappedState.limit = limit
	wrappedState.breakpoints = breakpoints
	wrappedState.outBuf = dst

	for i := range contentLen {
		wrappedState.wrapBufLine(content.Line(i), hasBreakpoints)
	}

	wrappedState.data = nil
	wrappedState.outBuf = nil
	wrapStatePool.Put(wrappedState)
}

// wrapBufLine processes a single line from a LinesBuf for wrapping.
func (s *wrapState) wrapBufLine(line []byte, hasBreakpoints bool) {
	if len(line) == 0 {
		s.outBuf.EmptyLine()

		return
	}

	if !lineExceedsLimitBytes(line, s.limit) {
		s.outBuf.WriteLine(line)

		return
	}

	s.data = line
	s.wrapOneLine(line, hasBreakpoints)
}

var wrapStatePool = sync.Pool{
	New: func() any {
		return &wrapState{
			lineBuf:   make([]byte, 0, 128), //nolint:mnd
			lineStyle: make([]byte, 0, 64),  //nolint:mnd
		}
	},
}

type wrapState struct {
	data        []byte
	limit       int
	breakpoints string
	curWidth    int

	word  wrapSpan
	space wrapSpan

	lineBuf []byte
	outBuf  *buffer.LinesBuf

	// lineStyle is the net active ANSI style state at the END of lineBuf.
	// Updated only when content is flushed into lineBuf (not when scanned).
	// Empty means no active style (either plain text or reset was the last SGR).
	lineStyle []byte
}

// wrapSpan tracks pending bytes and their cell width. A zero end marks an
// empty span; zero-width content can still have pending bytes.
type wrapSpan struct {
	start int
	end   int
	width int
}

func (span *wrapSpan) empty() bool {
	return span.end == 0
}

func (span *wrapSpan) add(start, end, width int) {
	if span.empty() {
		span.start = start
	}

	span.end = end
	span.width += width
}

//nolint:cyclop,funlen
func (s *wrapState) wrapOneLine(data []byte, hasBreakpoints bool) {
	s.curWidth = 0
	s.word = wrapSpan{}
	s.space = wrapSpan{}
	s.lineBuf = s.lineBuf[:0]
	s.lineStyle = s.lineStyle[:0]

	for pos := 0; pos < len(data); {
		start := pos
		byteI := data[pos]

		if byteI == '\x1b' {
			pos = SkipANSI(data, pos)
			s.word.add(start, pos, 0)

			continue
		}

		if charWidth, size, measured := matchMeasuredSequence(data, pos); measured {
			// A measured sequence is one glyph: never split or classify it by
			// its first byte (an ASCII-start keycap is still a word glyph).
			pos += size
			s.handleWordGlyph(start, pos, charWidth)

			continue
		}

		// In the wrapping pass, ASCII controls (including DEL) also occupy one cell.
		runeI, size, charWidth := rune(byteI), 1, 1
		if byteI >= 0x80 { //nolint:mnd
			runeI, size = utf8.DecodeRune(data[pos:])
			charWidth = runeWidth(runeI)
		}

		pos += size

		switch runeI {
		case '\n':
			s.handleNewline()
		case '\t':
			s.handleSpace(start, pos, wrapTabWidth)
		// Unicode whitespace other than U+00A0 (NBSP).
		case ' ', '\v', '\f', '\r', '\u0085', '\u1680',
			'\u2000', '\u2001', '\u2002', '\u2003', '\u2004', '\u2005',
			'\u2006', '\u2007', '\u2008', '\u2009', '\u200a',
			'\u2028', '\u2029', '\u202f', '\u205f', '\u3000':
			s.handleSpace(start, pos, charWidth)
		case '-':
			s.handleBreakpoint(start, pos, charWidth)
		default:
			if hasBreakpoints && s.isBreakpointRune(runeI) {
				s.handleBreakpoint(start, pos, charWidth)
			} else {
				s.handleWordGlyph(start, pos, charWidth)
			}
		}
	}

	s.flushRemaining()
}

func isANSISGR(seq []byte) bool {
	return len(seq) >= 3 && seq[0] == '\x1b' && seq[1] == '[' && seq[len(seq)-1] == 'm'
}

func isResetSeq(seq []byte) bool {
	return len(seq) == 3 && seq[2] == 'm' || len(seq) == 4 && seq[2] == '0' && seq[3] == 'm'
}

// updateLineStyleAfterFlush updates lineStyle based on ANSI sequences in the
// word/space data that was just flushed into lineBuf. data[start:end] was
// appended to lineBuf.
func (s *wrapState) updateLineStyleAfterFlush(start, end int) {
	pos := start

	for pos < end {
		if s.data[pos] != '\x1b' {
			pos++

			continue
		}

		seqEnd := SkipANSI(s.data, pos)
		seq := s.data[pos:seqEnd]

		if isANSISGR(seq) {
			if isResetSeq(seq) {
				s.lineStyle = s.lineStyle[:0]
			} else {
				s.lineStyle = append(s.lineStyle, seq...)
			}
		}

		pos = seqEnd
	}
}

func (s *wrapState) handleNewline() {
	if s.word.width != 0 || s.curWidth+s.space.width <= s.limit {
		s.flushWord()
	}

	s.newline()
}

func (s *wrapState) handleSpace(start, end int, runeW int) {
	s.flushWord()
	s.space.add(start, end, runeW)
}

func (s *wrapState) handleBreakpoint(start, end int, runeW int) {
	s.flushSpace()

	// Breakpoint doesn't fit on the current line: accumulate it with the
	// pending word so both move to the next line together.
	if s.curWidth+s.word.width+runeW > s.limit {
		if s.accumulateWord(start, end, runeW) {
			s.newline()
		}

		return
	}

	// Breakpoint fits: flush it with the pending word (if any).
	if s.word.empty() {
		s.appendRange(start, end, runeW)
		s.updateLineStyleAfterFlush(start, end)

		return
	}

	word := s.word
	s.appendRange(word.start, end, word.width+runeW)
	s.word = wrapSpan{}
	s.updateLineStyleAfterFlush(word.start, word.end)

	// Preserve the one-byte lookback when scanning the breakpoint.
	s.updateLineStyleAfterFlush(word.end-1, end)
}

// accumulateWord adds a glyph and reports overflow after counting pending space.
func (s *wrapState) accumulateWord(start, end int, runeW int) bool {
	s.word.add(start, end, runeW)

	return s.curWidth+s.word.width+s.space.width > s.limit
}

func (s *wrapState) handleWordGlyph(start, end int, runeW int) {
	if s.word.width+runeW > s.limit {
		s.flushWord()
	}

	if s.accumulateWord(start, end, runeW) {
		s.newline()
	}

	if s.word.width == s.limit {
		s.flushWord()
	}
}

func (s *wrapState) flushSpace() {
	if s.space.empty() {
		return
	}

	// Drop trailing spaces that would overflow the current line rather
	// than flushing them into lineBuf and making the line too wide.
	if s.word.width == 0 && s.curWidth+s.space.width > s.limit {
		s.space = wrapSpan{}

		return
	}

	s.flushSpan(&s.space)
}

func (s *wrapState) flushWord() {
	if s.word.empty() {
		return
	}

	s.flushSpace()
	s.flushSpan(&s.word)
}

func (s *wrapState) flushSpan(span *wrapSpan) {
	start, end := span.start, span.end
	s.appendRange(start, end, span.width)
	*span = wrapSpan{}

	s.updateLineStyleAfterFlush(start, end)
}

func (s *wrapState) appendRange(start, end, width int) {
	s.curWidth += width
	s.lineBuf = append(s.lineBuf, s.data[start:end]...)
}

func (s *wrapState) newline() {
	s.emitLine()
	s.curWidth = 0
	s.space = wrapSpan{}
}

// emitLine writes the current lineBuf content into the LinesBuf.
// If there are active ANSI styles at the end of the line, a reset is
// appended before emitting, and the styles are carried over to the next line.
func (s *wrapState) emitLine() {
	if len(s.lineBuf) == 0 {
		if len(s.lineStyle) > 0 {
			s.outBuf.WriteLine(s.lineStyle)
		} else {
			s.outBuf.EmptyLine()
		}

		return
	}

	if len(s.lineStyle) > 0 {
		// Active style at end of line: append reset, emit, then carry style to next line.
		s.outBuf.WriteLine(s.lineBuf, ansiReset)
		s.lineBuf = append(s.lineBuf[:0], s.lineStyle...)
	} else {
		s.outBuf.WriteLine(s.lineBuf)
		s.lineBuf = s.lineBuf[:0]
	}
}

func (s *wrapState) flushRemaining() {
	s.flushSpace()
	s.flushWord()

	if len(s.lineBuf) > 0 {
		s.emitLine()
	}
}

func (s *wrapState) isBreakpointRune(rn rune) bool {
	for _, bp := range s.breakpoints {
		if rn == bp {
			return true
		}
	}

	return false
}

// lineExceedsLimitBytes scans data and reports whether any line's cell width
// exceeds the given limit. It also returns true if data contains a newline,
// since that means the line needs splitting.
//
//nolint:mnd
func lineExceedsLimitBytes(data []byte, limit int) bool {
	width := 0
	pos := 0
	n := len(data)

	for pos < n {
		byteI := data[pos]
		switch {
		case byteI == '\n':
			return true
		case byteI == '\t':
			width += wrapTabWidth
			pos++
		case byteI == '\x1b':
			pos = SkipANSI(data, pos)

			continue
		case byteI < 0x20 || byteI == 0x7F:
			width++
			pos++
		default:
			size, glyphWidth := scanGlyph(data, pos)
			width += glyphWidth
			pos += size
		}

		if width > limit {
			return true
		}
	}

	return false
}
