// Derived from charm.land/bubbletea/v2. See pkg/tui/LICENSE.charmbracelet.

package zeroterm

const x10MouseLen = 6

// parseInput parses raw terminal input bytes into Messages.
// canHaveMoreData indicates that the read buffer was full and more data
// may be available; incomplete sequences should not be flushed.
//
//nolint:cyclop,mnd // X10 and CSI handle nil messages differently.
func parseInput(data []byte, canHaveMoreData bool) ([]Msg, int) {
	var msgs []Msg

	pos := 0
	for pos < len(data) {
		// Detect X10 mouse events first (before CSI parsing).
		// X10 format: ESC[M Cb Cx Cy. The 3 bytes after M are raw
		// (offset by 32), not valid CSI parameters, so they MUST be
		// consumed here before the CSI parser misinterprets them.
		//nolint:gosec // G602: safe - bounds check on left ensures pos+N < len(data)
		if pos+x10MouseLen <= len(data) && data[pos] == '\x1b' && data[pos+1] == '[' && data[pos+2] == 'M' {
			// Ignored X10 reports still occupy a nil message slot.
			msgs = append(msgs, parseX10Mouse(data, pos+3))
			pos += x10MouseLen

			continue
		}

		byteVal := data[pos]
		if byteVal == '\x1b' {
			msg, adv := parseEscape(data, pos, canHaveMoreData)
			if adv == pos {
				return msgs, pos
			}

			if msg != nil {
				msgs = append(msgs, msg)
			}

			pos = adv

			continue
		}

		if byteVal < 0x20 {
			msgs = append(msgs, parseControl(byteVal))
			pos++

			continue
		}

		if byteVal == 0x7F {
			msgs = append(msgs, KeyPressMsg{Key: "backspace"})
			pos++

			continue
		}

		decodedRune, size := decodeInputRune(data, pos)
		pos += size

		msgs = append(msgs, KeyPressMsg{Key: string(decodedRune)})
	}

	return msgs, pos
}

var ss3Key = map[byte]string{
	'P': "f1", 'Q': "f2", 'R': "f3", 'S': "f4",
}

// parseEscape handles an ESC byte at data[pos], returning a message (if any)
// and the next offset. A deferred lone ESC stays at pos. For a split CSI, the
// caller resumes after ESC [ and reads any remaining fields as keys.
func parseEscape(data []byte, pos int, canHaveMoreData bool) (Msg, int) {
	if pos+1 >= len(data) {
		if canHaveMoreData {
			return nil, pos
		}

		return KeyPressMsg{Key: "esc"}, pos + 1
	}

	if data[pos+1] == '[' {
		return parseCSI(data, pos+2, canHaveMoreData)
	}

	if data[pos+1] == 'O' && pos+2 < len(data) {
		key, ok := ss3Key[data[pos+2]]
		if !ok {
			key = "esc"
		}

		return KeyPressMsg{Key: key}, pos + ss3SequenceLen
	}

	return KeyPressMsg{Key: "esc"}, pos + 1
}

var csiKey = map[byte]string{
	'A': "up", 'B': "down", 'C': "right", 'D': "left", 'H': "home", 'F': "end",
}

var tildeCodeMap = map[int]string{
	1: "home", 2: "insert", 3: "delete", 4: "end",
	5: "pgup", 6: "pgdown",
	11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5",
	17: "f6", 18: "f7", 19: "f8", 20: "f9", 21: "f10",
	23: "f11", 24: "f12",
}

//nolint:cyclop
func parseCSI(data []byte, pos int, canHaveMoreData bool) (Msg, int) {
	start := pos

	// SGR mouse reports prefix the fields with '<'.
	isSGRMouse := pos < len(data) && data[pos] == '<'
	if isSGRMouse {
		pos++
	}

	fields, count, pos := scanDecimalFields(data, pos)

	if pos == len(data) {
		if canHaveMoreData {
			return nil, start
		}

		return nil, pos
	}

	final := data[pos]
	pos++

	if isSGRMouse {
		if final != 'M' || count < len(fields) {
			return nil, pos
		}

		mouseX := max(0, decimalValue(fields[1])-1)
		mouseY := max(0, decimalValue(fields[2])-1)

		return decodeMouseButton(decimalValue(fields[0]), mouseX, mouseY), pos
	}

	var base string

	switch final {
	case '~':
		base = tildeCodeMap[decimalValue(fields[0])]
	case 'Z':
		return KeyPressMsg{Key: "backtab"}, pos
	default:
		base = csiKey[final]
	}

	if base == "" {
		return nil, pos
	}

	return KeyPressMsg{Key: applyModifier(base, decimalValue(fields[1]))}, pos
}

// scanDecimalFields keeps the first three semicolon-separated decimal spans
// and returns the total field count and next offset. Empty fields count too.
func scanDecimalFields(data []byte, pos int) ([3][]byte, int, int) {
	var fields [3][]byte

	count := 0

	for {
		start := pos
		for pos < len(data) && data[pos] >= '0' && data[pos] <= '9' {
			pos++
		}

		if count < len(fields) {
			fields[count] = data[start:pos]
		}

		count++

		if pos == len(data) || data[pos] != ';' {
			return fields, count, pos
		}

		pos++
	}
}

// decimalValue preserves the input parser's zero for empty fields and int
// wraparound for oversized fields.
func decimalValue(digits []byte) int {
	value := 0
	for _, digit := range digits {
		value = value*10 + int(digit-'0') //nolint:mnd
	}

	return value
}

//nolint:mnd
func applyModifier(base string, mod int) string {
	switch mod {
	case 2:
		return "shift+" + base
	case 3:
		return "alt+" + base
	case 4:
		return "alt+shift+" + base
	case 5:
		return "ctrl+" + base
	case 6:
		return "ctrl+shift+" + base
	case 7:
		return "ctrl+alt+" + base
	case 8:
		return "ctrl+alt+shift+" + base
	default:
		return base
	}
}

// parseX10Mouse decodes the three bytes after ESC[M: each is offset by 32,
// and the coordinates are one-based.
//
//nolint:mnd
func parseX10Mouse(data []byte, cbPos int) Msg {
	return decodeMouseButton(
		int(data[cbPos])-32, max(0, int(data[cbPos+1])-33), max(0, int(data[cbPos+2])-33),
	)
}

const (
	bitWheel  = 0b0100_0000
	bitAdd    = 0b1000_0000
	bitMotion = 0b0010_0000
	bitsMask  = 0b0000_0011
)

func decodeMouseButton(button, mouseX, mouseY int) Msg {
	btn := button & bitsMask
	if button&bitWheel != 0 {
		switch btn {
		case 0:
			return MouseWheelMsg{X: mouseX, Y: mouseY, Button: MouseWheelUp}
		case 1:
			return MouseWheelMsg{X: mouseX, Y: mouseY, Button: MouseWheelDown}
		default:
			return nil
		}
	}

	if button&(bitAdd|bitMotion) != 0 {
		return nil
	}

	switch btn {
	case 0:
		return MouseClickMsg{X: mouseX, Y: mouseY, Button: MouseLeft}
	case 1:
		return MouseClickMsg{X: mouseX, Y: mouseY, Button: MouseMiddle}
	case 2:
		return MouseClickMsg{X: mouseX, Y: mouseY, Button: MouseRight}
	default:
		return nil
	}
}

//nolint:mnd
func decodeInputRune(data []byte, pos int) (rune, int) {
	if pos >= len(data) {
		return 0, 0
	}

	firstByte := data[pos]
	if firstByte < 0x80 {
		return rune(firstByte), 1
	}

	if firstByte < 0xC0 {
		return rune(firstByte), 1
	}

	decoded := rune(firstByte)
	size := 1

	switch {
	case decoded&0xE0 == 0xC0:
		if pos+1 < len(data) {
			decoded = rune(data[pos]&0x1F)<<6 | rune(data[pos+1]&0x3F)
			size = 2
		}
	case decoded&0xF0 == 0xE0:
		if pos+2 < len(data) {
			decoded = rune(data[pos]&0x0F)<<12 | rune(data[pos+1]&0x3F)<<6 | rune(data[pos+2]&0x3F)
			size = 3
		}
	case decoded&0xF8 == 0xF0:
		if pos+3 < len(data) {
			decoded = rune(data[pos]&0x07)<<18 | rune(data[pos+1]&0x3F)<<12 | rune(data[pos+2]&0x3F)<<6 | rune(data[pos+3]&0x3F)
			size = 4
		}
	}

	return decoded, size
}

var ctrlKeyMap = map[byte]string{
	0x0D: "enter", 0x09: "tab", 0x7F: "backspace", 0x0A: "enter",
	0x03: "ctrl+c", 0x04: "ctrl+d", 0x1A: "ctrl+z",
	0x15: "ctrl+u", 0x17: "ctrl+w", 0x12: "ctrl+r",
	0x01: "ctrl+a", 0x05: "ctrl+e", 0x0B: "ctrl+k",
}

func parseControl(byteVal byte) Msg {
	if key, ok := ctrlKeyMap[byteVal]; ok {
		return KeyPressMsg{Key: key}
	}

	if byteVal >= 1 && byteVal <= 26 {
		return KeyPressMsg{Key: "ctrl+" + string('a'+byteVal-1)}
	}

	return nil
}
