package zeroterm

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseInputKey(t *testing.T) {
	for _, tt := range []struct{ name, input, key string }{
		{"Letter", "a", "a"},
		{"Enter", "\r", "enter"},
		{"Tab", "\t", "tab"},
		{"Backspace", "\x7f", "backspace"},
		{"CtrlC", "\x03", "ctrl+c"},
		{"CtrlD", "\x04", "ctrl+d"},
		{"CtrlZ", "\x1a", "ctrl+z"},
		{"CtrlA", "\x01", "ctrl+a"},
		{"CtrlE", "\x05", "ctrl+e"},
		{"CtrlK", "\x0b", "ctrl+k"},
		{"CtrlU", "\x15", "ctrl+u"},
		{"CtrlW", "\x17", "ctrl+w"},
		{"CtrlR", "\x12", "ctrl+r"},
		{"CtrlLFallback", "\x06", "ctrl+f"},
		{"CtrlB", "\x02", "ctrl+b"},
		{"CtrlN", "\x0e", "ctrl+n"},
		{"Newline", "\n", "enter"},
		{"EscapeAlone", "\x1b", "esc"},
		{"ArrowUp", "\x1b[A", "up"},
		{"ArrowDown", "\x1b[B", "down"},
		{"ArrowRight", "\x1b[C", "right"},
		{"ArrowLeft", "\x1b[D", "left"},
		{"Home", "\x1b[H", "home"},
		{"End", "\x1b[F", "end"},
		{"HomeTilde", "\x1b[1~", "home"},
		{"EndTilde", "\x1b[4~", "end"},
		{"InsertKey", "\x1b[2~", "insert"},
		{"Delete", "\x1b[3~", "delete"},
		{"PageUp", "\x1b[5~", "pgup"},
		{"PageDown", "\x1b[6~", "pgdown"},
		{"F1VT", "\x1bOP", "f1"},
		{"F2VT", "\x1bOQ", "f2"},
		{"F3VT", "\x1bOR", "f3"},
		{"F4VT", "\x1bOS", "f4"},
		{"F1CSI", "\x1b[11~", "f1"},
		{"F5", "\x1b[15~", "f5"},
		{"F6", "\x1b[17~", "f6"},
		{"F7", "\x1b[18~", "f7"},
		{"F8", "\x1b[19~", "f8"},
		{"F9", "\x1b[20~", "f9"},
		{"F10", "\x1b[21~", "f10"},
		{"F11", "\x1b[23~", "f11"},
		{"F12", "\x1b[24~", "f12"},
		{"Backtab", "\x1b[Z", "backtab"},
		{"UTF8", "\xc3\xa9", "é"}, //nolint:gosmopolitan
		{"ShiftModifier", "\x1b[1;2A", "shift+up"},
		{"CtrlModifier", "\x1b[1;5A", "ctrl+up"},
		{"AltModifier", "\x1b[1;3A", "alt+up"},
		{"CtrlShiftModifier", "\x1b[1;6A", "ctrl+shift+up"},
		{"EmptyFirstField", "\x1b[;5A", "ctrl+up"},
		{"EmptyModifierAndExtraFields", "\x1b[1;;5;99A", "up"},
		{"WrappedTildeCodeAndModifier", "\x1b[18446744073709551617;18446744073709551618~", "shift+home"},
		{"EscOUnknown", "\x1bOX", "esc"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			msgs, consumed := parseInput([]byte(tt.input), false)
			require.Equal(t, []Msg{KeyPressMsg{Key: tt.key}}, msgs)
			assert.Equal(t, len(tt.input), consumed)
		})
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseInputMouse(t *testing.T) {
	tests := []struct {
		name, input string
		want        Msg
	}{
		{"SGRMouseLeftClick", "\x1b[<0;10;5M", MouseClickMsg{X: 9, Y: 4, Button: MouseLeft}},
		{"SGRMouseRightClick", "\x1b[<2;5;3M", MouseClickMsg{X: 4, Y: 2, Button: MouseRight}},
		{"SGRMouseWheelUp", "\x1b[<64;10;5M", MouseWheelMsg{X: 9, Y: 4, Button: MouseWheelUp}},
		{"SGRMouseWheelDown", "\x1b[<65;10;5M", MouseWheelMsg{X: 9, Y: 4, Button: MouseWheelDown}},
		{"X11MouseLeftClick", "\x1b[M *%", MouseClickMsg{X: 9, Y: 4, Button: MouseLeft}},
		{"X11MouseWheelUp", "\x1b[M`*%", MouseWheelMsg{X: 9, Y: 4, Button: MouseWheelUp}},
		{"X11MouseWheelDown", "\x1b[Ma*%", MouseWheelMsg{X: 9, Y: 4, Button: MouseWheelDown}},
		{"X10MouseMotionIgnored", "\x1b[M@*%", nil},
		{"X10WheelBeforeMotion", "\x1b[M\x80\x00\x01", MouseWheelMsg{Button: MouseWheelUp}},
		{"SGRWheelBeforeMotionWithEmptyAndExtraFields", "\x1b[<96;;0;9M", MouseWheelMsg{Button: MouseWheelUp}},
		{"SGRMouseMiddle", "\x1b[<1;5;3M", MouseClickMsg{X: 4, Y: 2, Button: MouseMiddle}},
		{"SGRMouseWheelDownAlt", "\x1b[<65;5;3M", MouseWheelMsg{X: 4, Y: 2, Button: MouseWheelDown}},
		{"SGRMouseWheelUpAlt", "\x1b[<64;5;3M", MouseWheelMsg{X: 4, Y: 2, Button: MouseWheelUp}},
		{"SGRMouseWheelDownStandard", "\x1b[<65;5;3M", MouseWheelMsg{X: 4, Y: 2, Button: MouseWheelDown}},
		{"SGRMouse1006LeftClick", "\x1b[<0;10;5M", MouseClickMsg{X: 9, Y: 4, Button: MouseLeft}},
		{"SGRMouse1006RightClick", "\x1b[<2;5;3M", MouseClickMsg{X: 4, Y: 2, Button: MouseRight}},
		{"SGRMouse1006WheelUp", "\x1b[<64;10;5M", MouseWheelMsg{X: 9, Y: 4, Button: MouseWheelUp}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, _ := parseInput([]byte(tt.input), false)
			require.Equal(t, []Msg{tt.want}, msgs)
		})
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseInputSequence(t *testing.T) {
	tests := []struct {
		name, input string
		want        []Msg
	}{
		{"MultipleKeys", "abc", []Msg{KeyPressMsg{Key: "a"}, KeyPressMsg{Key: "b"}, KeyPressMsg{Key: "c"}}},
		{"EscNonCSINonO", "\x1ba", []Msg{KeyPressMsg{Key: "esc"}, KeyPressMsg{Key: "a"}}},
		{"X11MouseDoesNotConsumeExtraBytes", "\x1b[M *%a", []Msg{
			MouseClickMsg{X: 9, Y: 4, Button: MouseLeft}, KeyPressMsg{Key: "a"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, _ := parseInput([]byte(tt.input), false)
			require.Equal(t, tt.want, msgs)
		})
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseInputNoMessage(t *testing.T) {
	tests := []struct{ name, input string }{
		{"EmptyInput", ""},
		{"UnprefixedMouseIgnored", "\x1b[9;5;3M"},
		{"SGRMouseUnsupportedWheel", "\x1b[<66;5;3M"},
		{"SGRMouseInsufficientParams", "\x1b[<0;5M"},
		{"SGRMouseMotionIgnored", "\x1b[<32;10;5M"},
		{"SGRMouse1006Release", "\x1b[<0;10;5m"},
		{"UnknownCSIFinalByte", "\x1b[X"},
		{"TildeUnknownCode", "\x1b[99~"},
		{"CSIIncomplete", "\x1b["},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, consumed := parseInput([]byte(tt.input), false)
			assert.Nil(t, msgs)
			assert.Equal(t, len(tt.input), consumed)
		})
	}
}

func TestParseInputSplitEscapes(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, input string
		want        []Msg
		consumed    int
	}{
		{"LoneEscapeWaits", "x\x1b", []Msg{KeyPressMsg{Key: "x"}}, 1},
		{"CSIFieldsFallBackToKeys", "\x1b[1;", []Msg{KeyPressMsg{Key: "1"}, KeyPressMsg{Key: ";"}}, 4},
		{"SS3FallsBackToKeys", "\x1bO", []Msg{KeyPressMsg{Key: "esc"}, KeyPressMsg{Key: "O"}}, 2},
		{"X10PrefixIsConsumedAsCSI", "\x1b[M ", []Msg{KeyPressMsg{Key: " "}}, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			msgs, consumed := parseInput([]byte(tt.input), true)
			assert.Equal(t, tt.want, msgs)
			assert.Equal(t, tt.consumed, consumed)
		})
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestApplyModifier(t *testing.T) {
	tests := []struct {
		mod  int
		want string
	}{
		{0, "up"},
		{2, "shift+up"},
		{3, "alt+up"},
		{4, "alt+shift+up"},
		{5, "ctrl+up"},
		{6, "ctrl+shift+up"},
		{7, "ctrl+alt+up"},
		{8, "ctrl+alt+shift+up"},
		{99, "up"}, // unknown modifier
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, applyModifier("up", tt.mod), "modifier %d", tt.mod)
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseControlRange(t *testing.T) {
	for ctrlByte := byte(1); ctrlByte <= 26; ctrlByte++ {
		t.Run(fmt.Sprintf("%02x", ctrlByte), func(t *testing.T) {
			msgs, _ := parseInput([]byte{ctrlByte}, false)
			require.Len(t, msgs, 1)
			key, ok := msgs[0].(KeyPressMsg)
			require.True(t, ok, "expected KeyPressMsg, got %T", msgs[0])
			assert.NotEmpty(t, key.Key)
		})
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestParseControlSpecial(t *testing.T) {
	assert.Nil(t, parseControl(0x00), "NUL should produce no message")
	assert.Equal(t, KeyPressMsg{Key: "backspace"}, parseControl(0x7f))
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestDecodeInputRune(t *testing.T) {
	tests := []struct {
		name, input string
		size        int
		want        rune // -1 when only byte consumption is asserted
	}{
		{"ContinuationByte", "\x80", 1, 0x80},
		{"Incomplete2Byte", "\xc3", 1, -1},
		{"Incomplete3Byte", "\xe4\xb8", 1, -1},
		{"Incomplete4Byte", "\xf0\x9f\x93", 1, -1},
		{"OutOfBounds", "", 0, 0},
		{"Complete2Byte", "\xc3\xa9", 2, 0xe9},
		{"Complete3Byte", "\xe4\xb8\x96", 3, 0x4e16},
		{"Complete4Byte", "\xf0\x9f\x93\xa6", 4, 0x1f4e6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoded, size := decodeInputRune([]byte(tt.input), 0)
			assert.Equal(t, tt.size, size)

			if tt.want >= 0 {
				assert.Equal(t, tt.want, decoded, "decoded rune %U", decoded)
			}
		})
	}
}
