package executioner

import (
	"bytes"
	"slices"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

var (
	carriageReturn = []byte("\r")
	tabToSpaces    = []byte("    ")
)

const escByte = '\x1b'

type terminalCursor uint8

const (
	cursorInLine terminalCursor = iota
	cursorOnNewLine
	cursorAtColZero
)

// terminalProcessor owns the cursor and partial escape sequence across reads.
type terminalProcessor struct {
	output  *buffer.LinesBufVer
	cursor  terminalCursor
	pending []byte
}

// process handles a single read's worth of PTY output, splitting on \r and
// applying terminal semantics:
//
//   - \r (carriage return): move cursor to column 0 - subsequent content
//     overwrites the current line
//   - \n (line feed): commit current line, start a new one
//   - \r\n: standard PTY line ending - commit current line, start new one
//   - \x1b[K: erase to end of line - stripped before processing
//   - \x1b[?25h/\x1b[?25l: show/hide cursor - stripped before processing
//
// SGR sequences (\x1b[...m) are preserved - they carry color/style info.
func (tp *terminalProcessor) process(buf []byte) {
	buf = tp.prependPending(buf)
	buf = tp.stripPendingANSI(buf)
	buf = style.SanitizeTerminalOutput(nil, buf)
	buf = expandTabs(buf)

	if len(buf) == 0 {
		return
	}

	endsWithNewline := buf[len(buf)-1] == '\n'
	segments := bytes.Split(buf, carriageReturn)
	lastSeg := len(segments) - 1

	for segIdx, seg := range segments {
		isLast := segIdx == lastSeg
		tp.processSegment(applyBackspaces(seg), segIdx, isLast, endsWithNewline)
	}

	// Remember a trailing newline without emitting a spurious empty line.
	// A trailing CR, including a CR followed only by ANSI, instead leaves
	// a progress line to overwrite (but CRLF starts a fresh line).
	tail := segments[lastSeg]
	switch {
	case endsWithNewline:
		tp.cursor = cursorOnNewLine
	case lastSeg > 0 && bytes.IndexByte(tail, '\n') < 0 && !style.HasVisibleContent(tail):
		tp.cursor = cursorAtColZero
	default:
		tp.cursor = cursorInLine
	}

	tp.trimANSIOnlyTrailingLines()
}

// prependPending combines any partial trailing bytes from the previous read
// with the current read's buffer.
func (tp *terminalProcessor) prependPending(buf []byte) []byte {
	if len(tp.pending) == 0 {
		return buf
	}

	combined := make([]byte, 0, len(tp.pending)+len(buf))
	combined = append(combined, tp.pending...)
	combined = append(combined, buf...)
	tp.pending = tp.pending[:0]

	return combined
}

// stripPendingANSI detects and saves any incomplete ANSI escape sequence at
// the end of buf (split by a PTY read boundary) so it can be prepended to the
// next read. Returns buf with the incomplete suffix removed.
func (tp *terminalProcessor) stripPendingANSI(buf []byte) []byte {
	pending := trailingIncompleteANSI(buf)
	if len(pending) == 0 {
		tp.pending = tp.pending[:0]

		return buf
	}

	// Copy: callers reuse the read buffer, so a subslice would be overwritten
	// before the next read is processed.
	tp.pending = append(tp.pending[:0], pending...)

	return buf[:len(buf)-len(pending)]
}

// expandTabs replaces \t with 4 spaces.
func expandTabs(buf []byte) []byte {
	if bytes.IndexByte(buf, '\t') < 0 {
		return buf
	}

	return bytes.ReplaceAll(buf, []byte("\t"), tabToSpaces)
}

// trailingIncompleteANSI detects whether buf ends with an incomplete ANSI
// escape sequence that was split by a PTY read boundary. If so, returns the
// partial bytes to be prepended to the next read. This prevents partial
// escape sequences from being processed as visible output.
//
// Handles CSI (\x1b[...<final>), OSC (\x1b]...<BEL/ST>), DCS-style strings
// (DCS/SOS/PM/APC terminated by ST), and bare ESC sequences. SGR color
// sequences (\x1b[...m) are also caught here when split across reads.
func trailingIncompleteANSI(buf []byte) []byte {
	escIdx := bytes.LastIndexByte(buf, escByte)
	if escIdx < 0 {
		return nil
	}

	if escIdx == len(buf)-1 {
		return buf[escIdx:] // lone ESC, incomplete
	}

	switch buf[escIdx+1] {
	case 'P', 'X', '^', '_':
		return trailingIncompleteSTString(buf, escIdx)
	}

	end := style.SkipANSI(buf, escIdx)
	if end < len(buf) {
		return nil // complete sequence with content after it
	}

	return trailingIncompleteByType(buf, escIdx)
}

// trailingIncompleteSTString returns buf[escIdx:] when the string sequence
// starting at escIdx has no ST terminator before the end of the buffer.
func trailingIncompleteSTString(buf []byte, escIdx int) []byte {
	for pos := escIdx + 2; pos+1 < len(buf); pos++ {
		if buf[pos] == escByte && buf[pos+1] == '\\' {
			return nil // complete
		}
	}

	return buf[escIdx:] // incomplete
}

// trailingIncompleteByType checks whether the ANSI escape starting at escIdx
// is complete based on its type (CSI, OSC, or bare ESC). Returns the partial
// bytes if incomplete, nil if complete.
func trailingIncompleteByType(buf []byte, escIdx int) []byte {
	switch buf[escIdx+1] {
	case '[':
		return trailingIncompleteCSI(buf, escIdx)
	case ']':
		return trailingIncompleteOSC(buf, escIdx)
	default:
		// Bare ESC (2-byte C1 code like \x1bM): always complete with 2 bytes
		return nil
	}
}

// trailingIncompleteCSI checks if a CSI sequence (\x1b[...<final>) starting at
// escIdx is complete. A CSI is complete iff SkipANSI found a final byte
// (0x40-0x7E) that is not the '[' introducer itself.
func trailingIncompleteCSI(buf []byte, escIdx int) []byte {
	end := style.SkipANSI(buf, escIdx)
	if end-1 > escIdx+1 && buf[end-1] >= 0x40 && buf[end-1] <= 0x7E {
		return nil // complete
	}

	return buf[escIdx:] // incomplete
}

// trailingIncompleteOSC checks if an OSC sequence (\x1b]...<BEL/ST>) starting
// at escIdx is complete. An OSC is complete iff it ends with BEL (0x07) or
// ST (\x1b\\).
func trailingIncompleteOSC(buf []byte, escIdx int) []byte {
	last := buf[len(buf)-1]
	if last == 0x07 { //nolint:mnd
		return nil // complete (BEL terminator)
	}

	if len(buf) >= 2 && buf[len(buf)-2] == escByte && last == '\\' {
		return nil // complete (ST terminator)
	}

	return buf[escIdx:] // incomplete
}

func (tp *terminalProcessor) processSegment(seg []byte, segIdx int, isLast, endsWithNewline bool) {
	nlIdx := bytes.IndexByte(seg, '\n')
	if nlIdx < 0 {
		tp.processNoNewlineSegment(seg, segIdx)

		return
	}

	tp.processPreNewlineContent(seg[:nlIdx], segIdx, nlIdx)
	tp.processPostNewlines(seg[nlIdx+1:], isLast, endsWithNewline)
}

// processNoNewlineSegment handles a segment with no \n.
// segIdx==0: first segment (no preceding \r in this read).
// segIdx>0:  content after a \r, cursor at column 0, overwrite.
func (tp *terminalProcessor) processNoNewlineSegment(seg []byte, segIdx int) {
	if segIdx == 0 {
		tp.writeFirstSegmentContent(seg)

		return
	}

	if len(seg) == 0 {
		return
	}

	if style.HasVisibleContent(seg) {
		tp.output.OverrideLastLine(seg)
	}

	tp.cursor = cursorInLine
}

// processPreNewlineContent handles content before the first \n in a segment.
// segIdx==0: first segment (no preceding \r).
// segIdx>0:  after a \r, cursor at column 0.
func (tp *terminalProcessor) processPreNewlineContent(preChunk []byte, segIdx, nlIdx int) {
	if segIdx == 0 {
		tp.writeFirstSegmentContent(preChunk)

		return
	}

	tp.writeOverridePreChunk(preChunk, nlIdx)
}

// writeFirstSegmentContent writes content that is NOT preceded by \r in this
// read. The cursor position from the previous read determines behavior:
//   - cursorAtColZero: previous read ended with \r → overwrite last line
//   - cursorOnNewLine: previous read ended with \n → start new line
//   - cursorInLine:    cursor mid-line → append to current line
func (tp *terminalProcessor) writeFirstSegmentContent(data []byte) {
	switch tp.cursor {
	case cursorAtColZero:
		if len(data) > 0 {
			tp.output.OverrideLastLine(data)
		}

		tp.cursor = cursorInLine
	case cursorOnNewLine:
		tp.output.Write(data)
		tp.cursor = cursorInLine
	case cursorInLine:
		appendLineContent(tp.output, data)
	}
}

// writeOverridePreChunk handles pre-\n content after a \r.
// \r returns cursor to column 0, so this overwrites the current line.
func (tp *terminalProcessor) writeOverridePreChunk(preChunk []byte, nlIdx int) {
	switch {
	case nlIdx > 0:
		tp.output.OverrideLastLine(preChunk)
		tp.cursor = cursorInLine
	case nlIdx == 0 && tp.cursor != cursorInLine:
		tp.output.Write(nil)
		tp.cursor = cursorInLine
	}
}

// processPostNewlines processes data after the first \n in a segment,
// writing complete lines. The trailing newline artifact is handled by
// skipping an empty final chunk on the last segment when endsWithNewline.
func (tp *terminalProcessor) processPostNewlines(data []byte, isLast, endsWithNewline bool) {
	for {
		nlIdx := bytes.IndexByte(data, '\n')
		if nlIdx < 0 {
			if !isLast || len(data) != 0 || !endsWithNewline {
				tp.output.Write(data)
			}

			return
		}

		tp.output.Write(data[:nlIdx])
		data = data[nlIdx+1:]
	}
}

// trimANSIOnlyTrailingLines removes trailing lines that contain only ANSI
// escape sequences with no visible content. Intentional empty lines
// (from \n\n) are preserved.
func (tp *terminalProcessor) trimANSIOnlyTrailingLines() {
	for tp.output.Len() > 0 {
		last := tp.output.LastLine()
		if len(last) == 0 {
			break
		}

		if style.HasVisibleContent(last) {
			break
		}

		tp.output.RemoveLastLine()
	}
}

// appendLineContent appends data to the last line in the output buffer.
// If the buffer is empty, a new line is created.
func appendLineContent(buf *buffer.LinesBufVer, data []byte) {
	if len(data) == 0 {
		return
	}

	if buf.Len() == 0 {
		buf.Write(data)

		return
	}

	last := buf.LastLine()
	combined := make([]byte, 0, len(last)+len(data))
	combined = append(combined, last...)
	combined = append(combined, data...)
	buf.OverrideLastLine(combined)
}

// finish drops the transient progress line that would have been overwritten
// by the next update.
func (tp *terminalProcessor) finish() {
	if tp.cursor == cursorAtColZero && tp.output.Len() > 0 {
		tp.output.RemoveLastLine()
	}

	tp.cursor = cursorInLine
}

// applyBackspaces simulates terminal backspace (\b) processing on a single
// line segment. For each \b it removes the preceding visible character.
// Returns data unchanged (zero-copy) when no \b is present.
func applyBackspaces(data []byte) []byte {
	idx := bytes.IndexByte(data, '\b')
	if idx < 0 {
		return data
	}

	out := make([]byte, 0, len(data))
	out = append(out, data[:idx]...)
	lastVisible := findLastVisible(out)

	for pos := idx; pos < len(data); pos++ {
		char := data[pos]

		if char == '\b' {
			if lastVisible >= 0 {
				out = out[:lastVisible]
				lastVisible = findLastVisible(out)
			}

			continue
		}

		if char == escByte {
			end := style.SkipANSI(data, pos)
			out = append(out, data[pos:end]...)
			pos = end - 1

			continue
		}

		out = append(out, char)

		if char == '\n' || char == '\r' || byteWidth(char) > 0 {
			lastVisible = len(out) - 1
		}
	}

	return out
}

// findLastVisible returns the byte index of the last visible character in
// data, or -1 if none is found.
func findLastVisible(data []byte) int {
	for i, v := range slices.Backward(data) {
		if byteWidth(v) > 0 || v == '\n' || v == '\r' {
			return i
		}
	}

	return -1
}

// byteWidth returns the terminal cell width of a single byte.
func byteWidth(b byte) int {
	switch {
	case b >= 0x20 && b < 0x7F:
		return 1
	case b == '\t':
		return 4 //nolint:mnd
	default:
		return 0
	}
}
