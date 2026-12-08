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
	buf = tp.joinSplitEscape(buf)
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

// joinSplitEscape rejoins the previous partial escape and saves any incomplete suffix.
func (tp *terminalProcessor) joinSplitEscape(buf []byte) []byte {
	if len(tp.pending) != 0 {
		combined := make([]byte, 0, len(tp.pending)+len(buf))
		combined = append(combined, tp.pending...)
		buf = append(combined, buf...)
	}

	// Copy: callers reuse the read buffer, so a subslice would be overwritten
	// before the next read is processed.
	pending := trailingIncompleteANSI(buf)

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

	escape := buf[escIdx:]
	if len(escape) == 1 {
		return escape // lone ESC, incomplete
	}

	// This is the last ESC, so there is no later ST terminator.
	switch escape[1] {
	case 'P', 'X', '^', '_':
		return escape
	case '[':
		if incompleteCSI(escape) {
			return escape
		}
	case ']':
		if bytes.IndexByte(escape[2:], '\a') < 0 {
			return escape
		}
	}

	return nil
}

func incompleteCSI(escape []byte) bool {
	end := style.SkipANSI(escape, 0)
	final := escape[end-1]

	// The introducer '[' cannot itself count as the final byte.
	return end == len(escape) && (end == 2 || final < 0x40 || final > 0x7E)
}

func (tp *terminalProcessor) processSegment(seg []byte, segIdx int, isLast, endsWithNewline bool) {
	firstLine, rest, lineFeed := bytes.Cut(seg, []byte{'\n'})

	if segIdx == 0 {
		tp.writeFirstSegmentContent(firstLine)
	} else {
		tp.writeAfterCR(firstLine, lineFeed)
	}

	if lineFeed {
		tp.processPostNewlines(rest, isLast, endsWithNewline)
	}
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

// A line feed commits even ANSI-only content. Otherwise only visible text overwrites the line.
func (tp *terminalProcessor) writeAfterCR(data []byte, lineFeed bool) {
	switch {
	case len(data) > 0:
		if lineFeed || style.HasVisibleContent(data) {
			tp.output.OverrideLastLine(data)
		}
	case lineFeed && tp.cursor != cursorInLine:
		tp.output.Write(nil)
	default:
		return
	}

	tp.cursor = cursorInLine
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
		if len(last) == 0 || style.HasVisibleContent(last) {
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

		if backspaceStop(char) {
			lastVisible = len(out) - 1
		}
	}

	return out
}

// findLastVisible returns the byte index of the last visible character in
// data, or -1 if none is found.
func findLastVisible(data []byte) int {
	for i, v := range slices.Backward(data) {
		if backspaceStop(v) {
			return i
		}
	}

	return -1
}

// Backspaces stop on printable ASCII, tabs and line breaks.
func backspaceStop(b byte) bool {
	return (b >= 0x20 && b < 0x7F) || b == '\t' || b == '\n' || b == '\r'
}
