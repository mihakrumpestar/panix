package style

import (
	"unicode/utf8"
)

const (
	// asciiLimit is the first byte outside the 7-bit ASCII range.
	asciiLimit = 0x80
	// c1ControlEnd is the last Unicode C1 control (8-bit terminal control).
	c1ControlEnd = 0x9F
	// bel terminates OSC sequences.
	bel = 0x07
)

// SanitizeTerminalOutput appends the safe subset of src to dst and returns the
// extended slice. Safe output is:
//
//   - printable ASCII and valid non-control UTF-8
//   - '\n', '\t', '\r' and '\b' (callers implement their own cursor semantics)
//   - SGR sequences: CSI ... m (colour, bold, reset, and similar styling)
//
// Every other escape sequence is removed: cursor movement, erase, DEC private
// modes, OSC (including clipboard OSC 52 and hyperlink OSC 8), DCS, SOS, PM,
// APC, and bare two-byte escapes. Incomplete escape sequences are also dropped
// so a truncated sequence can never splice into following terminal input.
//
// The function is the single sanitizer shared by the target-output boundary
// (internal/executioner) and the final TUI frame guard (pkg/tui/zeroterm).
func SanitizeTerminalOutput(dst, src []byte) []byte {
	for pos := 0; pos < len(src); {
		byteI := src[pos]

		if byteI == '\x1b' {
			end, keep := scanEscape(src, pos)
			if keep {
				dst = append(dst, src[pos:end]...)
			}

			pos = end

			continue
		}

		var size int

		dst, size = appendSafeByte(dst, src[pos:])
		pos += size
	}

	return dst
}

// appendSafeByte appends one safe byte or decoded UTF-8 rune from src and
// returns the number of input bytes consumed. Unsafe input is dropped.
func appendSafeByte(dst, src []byte) ([]byte, int) {
	byteI := src[0]

	if isAllowedControl(byteI) {
		return append(dst, byteI), 1
	}

	if byteI < 0x20 || byteI == 0x7F {
		return dst, 1
	}

	if byteI < asciiLimit {
		return append(dst, byteI), 1
	}

	decodedRune, size := utf8.DecodeRune(src)
	if decodedRune == utf8.RuneError && size == 1 {
		return dst, 1 // invalid UTF-8 byte
	}

	if decodedRune >= asciiLimit && decodedRune <= c1ControlEnd {
		return dst, size // Unicode C1 control (8-bit terminal control range)
	}

	return append(dst, src[:size]...), size
}

// isAllowedControl reports whether b is a control byte whose effect is handled
// by panix rather than by the physical terminal.
func isAllowedControl(b byte) bool {
	switch b {
	case '\n', '\t', '\r', '\b':
		return true
	default:
		return false
	}
}

// scanEscape inspects the escape sequence starting at pos (which points at
// ESC) and returns the position just past it plus whether it is an SGR
// sequence to keep.
func scanEscape(src []byte, pos int) (int, bool) {
	if pos+1 >= len(src) {
		return len(src), false // lone trailing ESC
	}

	switch src[pos+1] {
	case '[':
		end, final := scanCSIEnd(src, pos+2)
		if final == 0 {
			return len(src), false // drop the remainder of a malformed CSI
		}

		return end, final == 'm'
	case ']':
		return scanStringSequence(src, pos+2, true), false
	case 'P', 'X', '^', '_':
		// DCS, SOS, PM, APC: all terminated by ST (ESC \).
		return scanStringSequence(src, pos+2, false), false

	default:
		// Bare two-byte escape (for example ESC c or ESC M). Drop both bytes
		// only for the 0x40-0x5F final-byte range; any other following byte
		// is stray printable data, so drop just the ESC and keep the byte.
		if src[pos+1] >= 0x40 && src[pos+1] <= 0x5F {
			return pos + 2, false
		}

		return pos + 1, false
	}
}

// scanCSIEnd scans from just past ESC [. If the final byte is missing, it
// returns the first unconsumed position and a zero final byte. Width measurement
// resumes there, while the terminal sanitizer drops the rest of the input.
func scanCSIEnd(src []byte, next int) (int, byte) {
	for next < len(src) && src[next] >= 0x20 && src[next] <= 0x3F {
		next++
	}

	if next < len(src) && src[next] >= 0x40 && src[next] <= 0x7E {
		return next + 1, src[next]
	}

	return next, 0
}

// scanStringSequence scans a string control body until ST (ESC \) or, for OSC,
// BEL. An unterminated sequence consumes the rest of the buffer.
func scanStringSequence(src []byte, next int, osc bool) int {
	for ; next < len(src); next++ {
		if osc && src[next] == bel {
			return next + 1
		}

		if src[next] == '\x1b' && next+1 < len(src) && src[next+1] == '\\' {
			return next + 2
		}
	}

	return len(src)
}
