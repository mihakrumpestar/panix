package executioner

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProcessTerminalOutput_BasicWrites(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"first output", []string{"hello"}, []string{"hello"}},
		{"trailing newline", []string{"hello\r\n"}, []string{"hello"}},
		{"CRLF output", []string{"line1\r\nline2\r\nline3"}, []string{"line1", "line2", "line3"}},
		{"CRLF trailing", []string{"line1\r\nline2\r\n"}, []string{"line1", "line2"}},
		{"bare newline", []string{"a\nb\nc"}, []string{"a", "b", "c"}},
		{"bare newline trailing", []string{"a\nb\nc\n"}, []string{"a", "b", "c"}},
		{"bare newline in first segment", []string{"line1\nline2"}, []string{"line1", "line2"}},
		{"intentional empty line", []string{"hello\n\nworld\n"}, []string{"hello", "", "world"}},
		{"intentional empty CRLF", []string{"hello\r\n\r\nworld\r\n"}, []string{"hello", "", "world"}},
	})
}

func TestProcessTerminalOutput_CarriageReturn(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"overwrite", []string{"old\rnew"}, []string{"new"}},
		{"progress bar", []string{"10%\r50%\r100%"}, []string{"100%"}},
		{"progress then newline", []string{"[===   ]\r[======]\r[=========]\r\n"}, []string{"[=========]"}},
		{"CR then content", []string{"\rnew"}, []string{"new"}},
		{"trailing CR", []string{"hello\r"}, []string{"hello"}},
	})
}

func TestProcessTerminalOutput_MultiRead(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"two reads separate lines", []string{"hello\r\n", "world\r\n"}, []string{"hello", "world"}},
		{"three reads", []string{"line1\r\n", "line2\r\n", "line3\r\n"}, []string{"line1", "line2", "line3"}},
		{"append then new line", []string{"hello", " world\r\n"}, []string{"hello world"}},
		{"append to last line", []string{"hello", " world"}, []string{"hello world"}},
		{"nix output then next", []string{"\x1b[0m/nix/store/abc\r\n", "Checking...\r\n"}, []string{"\x1b[0m/nix/store/abc", "Checking..."}},
		{"progress then done", []string{"[===   ]\r[======]\r[=========]\r\n", "Done!\r\n"}, []string{"[=========]", "Done!"}},
		{"multi-read intentional empty", []string{"hello\r\n", "\r\n", "world\r\n"}, []string{"hello", "", "world"}},
	})
}

func TestProcessTerminalOutput_PendingNewline(t *testing.T) {
	t.Parallel()

	proc := processTestReads("hello\r\n")
	assert.Equal(t, cursorOnNewLine, proc.cursor)

	proc.process([]byte("world"))
	assert.Equal(t, cursorInLine, proc.cursor)
	assertLines(t, proc.output, []string{"hello", "world"})
}

func TestProcessTerminalOutput_CursorAcrossReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		firstRead  string
		wantCursor terminalCursor
		nextRead   string
		want       []string
	}{
		{"pending newline then overwrite", "hello\r\n", cursorOnNewLine, "\roverwritten", []string{"hello", "overwritten"}},
		{"pending newline then CR and CRLF", "line1\r\n", cursorOnNewLine, "\rline2\r\n", []string{"line1", "line2"}},
		{
			"progress then Nix error",
			"[0/1 built] building foo\x1b[0m\x1b[K\r", cursorAtColZero,
			"\x1b[K\x1b[31;1merror:\x1b[0m hash mismatch\r\n",
			[]string{"\x1b[31;1merror:\x1b[0m hash mismatch"},
		},
		{
			"Nix error then progress",
			"            got:    sha256-cafebabe\x1b[0m\x1b[0m\r\n", cursorOnNewLine,
			"\r[8/835 built (1 failed)] building rust\x1b[0m\x1b[K\r",
			[]string{
				"            got:    sha256-cafebabe\x1b[0m\x1b[0m",
				"[8/835 built (1 failed)] building rust\x1b[0m",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.firstRead)
			assert.Equal(t, test.wantCursor, proc.cursor, "cursor after first read %q", test.firstRead)

			proc.process([]byte(test.nextRead))
			assertLines(t, proc.output, test.want)
		})
	}
}

func TestProcessTerminalOutput_ANSIOnly(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"ANSI reset only", []string{"\x1b[0m\n"}, nil},
		{"ANSI color only", []string{"\x1b[31m\n"}, nil},
		{"multiple ANSI only", []string{"\x1b[1;32m\x1b[0m\n"}, nil},
		{"ANSI reset overwrite", []string{"real content\r\x1b[0m\n"}, nil},
		{"ANSI with visible content", []string{"\x1b[31mred\x1b[0m\n"}, []string{"\x1b[31mred\x1b[0m"}},
	})
}

func TestProcessTerminalOutput_SanitizesControlSequences(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"SGR kept", []string{"\x1b[31mred\x1b[0m\r\n"}, []string{"\x1b[31mred\x1b[0m"}},
		{"OSC 52 stripped", []string{"ok\x1b]52;c;c2VjcmV0\x07done\r\n"}, []string{"okdone"}},
		{"OSC 8 stripped", []string{"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\\r\n"}, []string{"link"}},
		{"DCS stripped", []string{"a\x1bPpayload\x1b\\b\r\n"}, []string{"ab"}},
		{"CSI cursor and erase stripped", []string{"a\x1b[2J\x1b[1;1H\x1b[Kb\r\n"}, []string{"ab"}},
		{"erase line stripped", []string{"before\x1b[Kafter\r\n"}, []string{"beforeafter"}},
		{"DEC private mode stripped", []string{"a\x1b[?25lb\x1b[?25h\r\n"}, []string{"ab"}},
		{"plain text and newlines kept", []string{"line1\nline2\r\n"}, []string{"line1", "line2"}},
	})
}

func TestProcessTerminalOutput_EscapeSplitAcrossReads(t *testing.T) {
	t.Parallel()

	tests := []terminalReadCase{
		{"SGR split", []string{"\x1b[3", "1mgreen\r\n"}, []string{"\x1b[31mgreen"}},
		{"OSC split", []string{"a\x1b]52;c;c2Vj", "cmV0\x07b\r\n"}, []string{"ab"}},
		{"DCS split", []string{"a\x1bPsecret", "\x1b\\b\r\n"}, []string{"ab"}},
		{"CSI split", []string{"a\x1b[", "Kb\r\n"}, []string{"ab"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads()

			// Reuse one read buffer like readPTYOutput does, so a pending
			// partial sequence must not alias buffer bytes overwritten by
			// the next read.
			readBuf := make([]byte, 64)
			for _, read := range test.reads {
				bytesRead := copy(readBuf, read)
				proc.process(readBuf[:bytesRead])
			}

			assertLines(t, proc.output, test.want)
		})
	}
}

func TestProcessTerminalOutput_EmptyInput(t *testing.T) {
	t.Parallel()

	proc := processTestReads("")
	assertLines(t, proc.output, nil)

	proc.process([]byte("\x1b[K"))
	assertLines(t, proc.output, nil)
}

func TestProcessTerminalOutput_CarriageReturnAcrossReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		reads  []string
		want   []string
		wantCR bool
	}{
		{
			"progress then store path",
			[]string{"[1/1/2 built] building disko\r", "/nix/store/abc-disko\n"},
			[]string{"/nix/store/abc-disko"},
			false,
		},
		{
			"progress with ANSI then store path",
			[]string{"[\x1b[34;1m1\x1b[0m/1 built] building disko\r", "/nix/store/abc-disko\n"},
			[]string{"/nix/store/abc-disko"},
			false,
		},
		{
			"trailing CR sets CarriageReturn",
			[]string{"hello\r"},
			[]string{"hello"},
			true,
		},
		{
			"trailing CR then content overrides",
			[]string{"old\r", "new\n"},
			[]string{"new"},
			false,
		},
		{
			"pending newline then CR then content",
			[]string{"hello\r\n", "\r/nix/store/abc\n"},
			[]string{"hello", "/nix/store/abc"},
			false,
		},
		{
			// Regression: nix emits \x1b[?25h (DEC private "show cursor")
			// between the last \r and the final store path. When the PTY
			// read boundary splits after the ANSI-only segment, the store
			// path must still overwrite the "evaluating derivation" progress
			// line, not append to it.
			"ANSI-only trailing segment then store path",
			[]string{"evaluating derivation '...'\x1b[0m\x1b[K\r\x1b[K\x1b[?25h", "/nix/store/abc\r\n"},
			[]string{"/nix/store/abc"},
			false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.reads...)
			assertLines(t, proc.output, test.want)
			assert.Equal(t, test.wantCR, proc.cursor == cursorAtColZero, "cursor at column zero")
		})
	}
}

// TestProcessTerminalOutput_RealNixBuildOutput tests the exact raw PTY bytes
// captured from a real `nix build` invocation. The critical sequence is:
//
//	\revaluating derivation '...'\x1b[0m\x1b[K\r\x1b[K\x1b[?25h/nix/store/...\r\n
//
// nix emits \x1b[?25h (show cursor) between the last \r and the final store
// path. When the PTY read boundary splits after the ANSI-only segment, the
// store path must overwrite the "evaluating derivation" progress line.
func TestProcessTerminalOutput_RealNixBuildOutput(t *testing.T) {
	t.Parallel()

	// Exact raw bytes captured from PTY (see /tmp/opencode capture).
	raw := "\x1b[?25l\r\x1b[0m\x1b[K\r\x1b[K" +
		"\x1b[35;1mwarning:\x1b[0m Git tree '/home/krumpy-miha/repos/personal/infrastructure' is dirty\x1b[0m\r\n" +
		"\revaluating derivation 'git+file:///home/krumpy-miha/repos/personal/infrastructure#nixosConfigurations.personal-workstation.config.system.build.toplevel'\x1b[0m\x1b[K\r" + //nolint:lll
		"\x1b[K\x1b[?25h/nix/store/5wnyk59dnz2mf9k5mclg1bhk68i2whbp-nixos-system-personal-workstation-26.11.20260719.241313f\r\n"
	want := []string{
		"\x1b[35;1mwarning:\x1b[0m Git tree '/home/krumpy-miha/repos/personal/infrastructure' is dirty\x1b[0m",
		"/nix/store/5wnyk59dnz2mf9k5mclg1bhk68i2whbp-nixos-system-personal-workstation-26.11.20260719.241313f",
	}

	// This boundary, after show-cursor and before the store path, triggered the original bug.
	const showCursor = "\x1b[?25h"

	splitAt := strings.Index(raw, showCursor) + len(showCursor)
	runTerminalReadCases(t, []terminalReadCase{
		{"single read", []string{raw}, want},
		{"split after ANSI-only segment", []string{raw[:splitAt], raw[splitAt:]}, want},
	})

	t.Run("chunked reads", func(t *testing.T) {
		t.Parallel()

		proc := processChunkedTestReads([]byte(raw))

		require.GreaterOrEqual(t, proc.output.Len(), 2)
		assert.Contains(t, string(proc.output.Line(0)), "warning:")
		assert.Contains(t, string(proc.output.Line(1)), "/nix/store/")
		assert.NotContains(t, string(proc.output.Line(1)), "evaluating derivation",
			"progress line must be overwritten, not retained")
	})
}

func TestProcessTerminalOutput_NixMultilineError(t *testing.T) {
	t.Parallel()

	oneRead := "" +
		"\x1b[0m\x1b[K\r" +
		"\x1b[31;1merror:\x1b[0m hash mismatch in fixed-output derivation '...drv':\x1b[0m\r\n" +
		"         specified: sha256-deadbeef\x1b[0m\r\n" +
		"            got:    sha256-cafebabe\x1b[0m\x1b[0m"

	proc := processTestReads(oneRead)
	assertLines(t, proc.output, []string{
		"\x1b[31;1merror:\x1b[0m hash mismatch in fixed-output derivation '...drv':\x1b[0m",
		"         specified: sha256-deadbeef\x1b[0m",
		"            got:    sha256-cafebabe\x1b[0m\x1b[0m",
	})
}

func TestProcessTerminalOutput_NixWarningSurvivesProgressBars(t *testing.T) {
	t.Parallel()

	proc := processTestReads(
		"\x1b[0m\x1b[K\r" +
			"\x1b[K\x1b[35;1mwarning:\x1b[0m Git tree is dirty\x1b[0m\r\n\r" +
			"evaluating derivation\x1b[0m\x1b[K\r" +
			"querying info\x1b[0m\x1b[K\r",
	)

	assertLines(t, proc.output, []string{
		"\x1b[35;1mwarning:\x1b[0m Git tree is dirty\x1b[0m",
		"querying info\x1b[0m",
	})
	assert.Equal(t, cursorAtColZero, proc.cursor)

	for range 50 {
		proc.process([]byte(
			"\x1b[0m\x1b[K\r" +
				"[\x1b[32;1m0\x1b[0m/293 built, 0/47 copied]\x1b[0m\x1b[K\r",
		))
	}

	require.Equal(t, 2, proc.output.Len())
	assert.Contains(t, string(proc.output.Line(0)), "warning:")
	assert.Contains(t, string(proc.output.Line(1)), "built")

	proc.process([]byte(
		"\x1b[0m\x1b[K\r" +
			"\x1b[31;1merror:\x1b[0m hash mismatch\r\n" +
			"         specified: sha256-deadbeef\x1b[0m\r\n" +
			"            got:    sha256-cafebabe\x1b[0m\x1b[0m\r\n",
	))

	assertLines(t, proc.output, []string{
		"\x1b[35;1mwarning:\x1b[0m Git tree is dirty\x1b[0m",
		"\x1b[31;1merror:\x1b[0m hash mismatch",
		"         specified: sha256-deadbeef\x1b[0m",
		"            got:    sha256-cafebabe\x1b[0m\x1b[0m",
	})
}

func TestProcessTerminalOutput_NixFullWarningToError(t *testing.T) {
	t.Parallel()

	raw := []byte(
		"\x1b[0m\x1b[K\r" +
			"\x1b[K" +
			"\x1b[35;1mwarning:\x1b[0m Git tree is dirty\x1b[0m\r\n\r" +
			"evaluating derivation\x1b[0m\x1b[K\r" +
			"querying info\x1b[0m\x1b[K\r" +
			"\x1b[0m\x1b[K\r[\x1b[32;1m0\x1b[0m/293 built]\x1b[0m\x1b[K\r" +
			"\x1b[0m\x1b[K\r[\x1b[32;1m0\x1b[0m/238 built]\x1b[0m\x1b[K\r" +
			"\x1b[0m\x1b[K\r\x1b[K" +
			"\x1b[31;1merror:\x1b[0m hash mismatch\r\n" +
			"         specified: sha256-deadbeef\x1b[0m\r\n" +
			"            got:    sha256-cafebabe\x1b[0m\x1b[0m\r\n" +
			"\r[8/835 built (1 failed)] building rust\x1b[0m\x1b[K\r",
	)

	proc := processChunkedTestReads(raw)
	proc.finish()

	require.GreaterOrEqual(t, proc.output.Len(), 2)
	assert.Contains(t, string(proc.output.Line(0)), "warning:", "warning must survive chunked reads")
	assert.Contains(t, string(proc.output.Line(1)), "error:", "error must follow warning")
}

func TestTerminalProcessor_Finish(t *testing.T) {
	t.Parallel()

	tests := []terminalReadCase{
		{
			"nix copy progress removed",
			[]string{"[1/614/615 copied (1.2 GiB)] copying 615 paths\r"},
			nil,
		},
		{
			"nix copy with ANSI progress removed",
			[]string{"[\x1b[34;1m1\x1b[0m/\x1b[32;1m614\x1b[0m/615 copied]\r"},
			nil,
		},
		{
			"progress then real output kept",
			[]string{"[1/2 built]\r", "/nix/store/abc\r\n"},
			[]string{"/nix/store/abc"},
		},
		{
			"no CR preserves all lines",
			[]string{"hello\r\n", "world\r\n"},
			[]string{"hello", "world"},
		},
		{
			"pending newline without CR preserves lines",
			[]string{"hello\r\n"},
			[]string{"hello"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.reads...)
			proc.finish()
			assertLines(t, proc.output, test.want)
			assert.Equal(t, cursorInLine, proc.cursor)
		})
	}
}

func TestProcessTerminalOutput_Backspaces(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"simple backspace", []string{"abc\b\b\bdone\n"}, []string{"done"}},
		{
			"progress pattern with done",
			[]string{"Allocating group tables:  0/80\b\b\b\b\b     \b\b\b\b\bdone                            \n"},
			[]string{"Allocating group tables: done                            "},
		},
		{
			"backspace across combined content",
			[]string{"Creating filesystem with 2620672 4k blocks and 655360 inodes\n\t32768, 98304\n"},
			[]string{
				"Creating filesystem with 2620672 4k blocks and 655360 inodes",
				"    32768, 98304",
			},
		},
		{"backspace with carriage return", []string{"first\rsecond\b\bdone\n"}, []string{"secodone"}},
		{"backspace at start of segment", []string{"\b\ba\n"}, []string{"a"}},
		{"backspace erasing everything", []string{"abc\b\b\b\n"}, nil},
		{
			"multiple progress lines with backspaces",
			[]string{"Discarding device blocks:       0/2620672" +
				"\b\b\b\b\b\b\b\b\b\b\b\b\b\b\b               " +
				"\b\b\b\b\b\b\b\b\b\b\b\b\b\b\bdone                            \n"},
			[]string{"Discarding device blocks: done                            "},
		},
		{"no backspaces", []string{"normal line\n"}, []string{"normal line"}},
	})
}

func TestApplyBackspaces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"no backspace", "hello", "hello"},
		{"simple", "ab\bc", "ac"},
		{"multiple", "abc\b\b\bdone", "done"},
		{"at start", "\b\ba", "a"},
		{"erase all", "abc\b\b\b", ""},
		{"progress done", "0/80\b\b\b\b\b     \b\b\b\b\bdone", "done"},
		{"with newline", "abc\b\b\ndef\ndone", "a\ndef\ndone"},
		{"empty", "", ""},
		{"only backspace", "\b", ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := string(applyBackspaces([]byte(test.input)))
			assert.Equal(t, test.want, got, "applyBackspaces(%q)", test.input)
		})
	}
}

func TestProcessTerminalOutput_TabExpansion(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"simple tab", []string{"\t32768\n"}, []string{"    32768"}},
		{"tab mid line", []string{"hello\tworld\n"}, []string{"hello    world"}},
		{"multiple tabs", []string{"a\tb\tc\n"}, []string{"a    b    c"}},
		{"tab at start", []string{"\tdone\n"}, []string{"    done"}},
		{"no tabs", []string{"plain text\n"}, []string{"plain text"}},
		{"tab with backspaces", []string{"0/80\b\b\t\bdone\n"}, []string{"0/   done"}},
	})
}

// readPTYOutputTestCase describes one scripted readPTYOutput scenario.
type readPTYOutputTestCase struct {
	name         string
	reads        []scriptedStep
	wantErr      string
	wantContains []string
	wantLines    []string
}

// TestReadPTYOutput pins the io.Reader contract: io.EOF ends the stream
// without error (even when data arrives in the same read) and only genuine
// read errors are fatal.
func TestReadPTYOutput(t *testing.T) {
	t.Parallel()

	tests := []readPTYOutputTestCase{
		{
			name:  "EOF ends the stream",
			reads: []scriptedStep{{err: io.EOF}},
		},
		{
			name:  "zero-byte read with nil error ends the stream",
			reads: []scriptedStep{{data: ""}},
		},
		{
			name:      "data then EOF",
			reads:     []scriptedStep{{data: "hello\r\n"}, {err: io.EOF}},
			wantLines: []string{"hello"},
		},
		{
			name:      "data with EOF in one read",
			reads:     []scriptedStep{{data: "done\r\n", err: io.EOF}},
			wantLines: []string{"done"},
		},
		{
			name:         "data with fatal error keeps data",
			reads:        []scriptedStep{{data: "important\r\n", err: errors.New("boom")}},
			wantErr:      "pty read",
			wantContains: []string{"important", "PTY read error: boom"},
		},
		{
			name:         "genuine read error is fatal",
			reads:        []scriptedStep{{err: errors.New("disk on fire")}},
			wantErr:      "pty read",
			wantContains: []string{"PTY read error: disk on fire"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			runReadPTYOutputCase(t, test)
		})
	}
}

// runReadPTYOutputCase runs one scripted case and asserts the output contract.
func runReadPTYOutputCase(t *testing.T, test readPTYOutputTestCase) {
	t.Helper()

	ex := NewExecutioner(ExecutionerConf{Ctx: t.Context(), OnUpdateHook: func() {}})
	proc := processTestReads()

	err := ex.readPTYOutput(ex.conf.Ctx, &scriptedReader{steps: test.reads}, proc)

	for _, want := range test.wantContains {
		assert.Contains(t, proc.output.String(), want)
	}

	if test.wantErr != "" {
		require.ErrorContains(t, err, test.wantErr)

		return
	}

	require.NoError(t, err)
	assertLines(t, proc.output, test.wantLines)
	assert.NotContains(t, proc.output.String(), "PTY read error")
}

func TestConsolidateErrors_PreservesContextCanceled(t *testing.T) {
	t.Parallel()

	canceled := errors.Wrap(context.Canceled, "context canceled")

	tests := []struct {
		name         string
		waitErr      error
		readErr      error
		wantSentinel bool
	}{
		{"read only", nil, canceled, false},
		{"wait and read", errors.New("exit status 137"), canceled, true},
		{"wait only", canceled, nil, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := consolidateErrors(test.waitErr, test.readErr)
			require.Error(t, err)
			require.ErrorIs(t, err, context.Canceled)

			if test.wantSentinel {
				assert.ErrorIs(t, err, ErrWaitAndReadError)
			}
		})
	}
}

type terminalReadCase struct {
	name  string
	reads []string
	want  []string
}

func runTerminalReadCases(t *testing.T, tests []terminalReadCase) {
	t.Helper()

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.reads...)
			assertLines(t, proc.output, test.want)
		})
	}
}

func processTestReads(reads ...string) *terminalProcessor {
	proc := &terminalProcessor{output: buffer.NewLinesBufVer()}
	for _, read := range reads {
		proc.process([]byte(read))
	}

	return proc
}

func processChunkedTestReads(raw []byte) *terminalProcessor {
	const chunkSize = 15

	proc := processTestReads()
	for start := 0; start < len(raw); start += chunkSize {
		proc.process(raw[start:min(start+chunkSize, len(raw))])
	}

	return proc
}

func assertLines(t *testing.T, output *buffer.LinesBufVer, want []string) {
	t.Helper()

	if len(want) == 0 {
		assert.Zero(t, output.Len(), "expected no lines")

		return
	}

	got := make([]string, output.Len())
	for idx := range got {
		got[idx] = string(output.Line(idx))
	}

	assert.Equal(t, want, got)
}

// scriptedStep is one scripted Read result: data and/or err.
type scriptedStep struct {
	data string
	err  error
}

// scriptedReader replays scripted steps on successive Read calls, reporting
// io.EOF once the steps are exhausted.
type scriptedReader struct {
	steps []scriptedStep
	index int
}

func (r *scriptedReader) Read(dst []byte) (int, error) {
	if r.index >= len(r.steps) {
		return 0, io.EOF
	}

	step := r.steps[r.index]
	r.index++

	return copy(dst, step.data), step.err
}
