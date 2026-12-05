package executioner

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProcessTerminalOutput_BasicWrites(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"first output", "hello", []string{"hello"}},
		{"trailing newline", "hello\r\n", []string{"hello"}},
		{"CRLF output", "line1\r\nline2\r\nline3", []string{"line1", "line2", "line3"}},
		{"CRLF trailing", "line1\r\nline2\r\n", []string{"line1", "line2"}},
		{"bare newline", "a\nb\nc", []string{"a", "b", "c"}},
		{"bare newline trailing", "a\nb\nc\n", []string{"a", "b", "c"}},
		{"intentional empty line", "hello\n\nworld\n", []string{"hello", "", "world"}},
		{"intentional empty CRLF", "hello\r\n\r\nworld\r\n", []string{"hello", "", "world"}},
	})
}

func TestProcessTerminalOutput_CarriageReturn(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"overwrite", "old\rnew", []string{"new"}},
		{"progress bar", "10%\r50%\r100%", []string{"100%"}},
		{"progress then newline", "[===   ]\r[======]\r[=========]\r\n", []string{"[=========]"}},
		{"CR then content", "\rnew", []string{"new"}},
		{"trailing CR", "hello\r", []string{"hello"}},
	})
}

func TestProcessTerminalOutput_MultiRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		reads []string
		want  []string
	}{
		{"two reads separate lines", []string{"hello\r\n", "world\r\n"}, []string{"hello", "world"}},
		{"three reads", []string{"line1\r\n", "line2\r\n", "line3\r\n"}, []string{"line1", "line2", "line3"}},
		{"append then new line", []string{"hello", " world\r\n"}, []string{"hello world"}},
		{"nix output then next", []string{"\x1b[0m/nix/store/abc\r\n", "Checking...\r\n"}, []string{"\x1b[0m/nix/store/abc", "Checking..."}},
		{"progress then done", []string{"[===   ]\r[======]\r[=========]\r\n", "Done!\r\n"}, []string{"[=========]", "Done!"}},
		{"multi-read intentional empty", []string{"hello\r\n", "\r\n", "world\r\n"}, []string{"hello", "", "world"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.reads...)
			assertLines(t, proc.output, test.want)
		})
	}
}

func TestProcessTerminalOutput_PendingNewline(t *testing.T) {
	t.Parallel()

	proc := processTestReads("hello\r\n")
	assert.Equal(t, cursorOnNewLine, proc.cursor)

	proc.process([]byte("world"))
	assert.Equal(t, cursorInLine, proc.cursor)
	assertLines(t, proc.output, []string{"hello", "world"})
}

func TestProcessTerminalOutput_PendingNewlineOverwrite(t *testing.T) {
	t.Parallel()

	proc := processTestReads("hello\r\n")
	assert.Equal(t, cursorOnNewLine, proc.cursor)

	proc.process([]byte("\roverwritten"))
	assertLines(t, proc.output, []string{"hello", "overwritten"})
}

func TestProcessTerminalOutput_ANSIOnly(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"ANSI reset only", "\x1b[0m\n", nil},
		{"ANSI color only", "\x1b[31m\n", nil},
		{"multiple ANSI only", "\x1b[1;32m\x1b[0m\n", nil},
		{"ANSI reset overwrite", "real content\r\x1b[0m\n", nil},
		{"ANSI with visible content", "\x1b[31mred\x1b[0m\n", []string{"\x1b[31mred\x1b[0m"}},
	})
}

func TestProcessTerminalOutput_SanitizesControlSequences(t *testing.T) {
	t.Parallel()

	runTerminalReadCases(t, []terminalReadCase{
		{"SGR kept", "\x1b[31mred\x1b[0m\r\n", []string{"\x1b[31mred\x1b[0m"}},
		{"OSC 52 stripped", "ok\x1b]52;c;c2VjcmV0\x07done\r\n", []string{"okdone"}},
		{"OSC 8 stripped", "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\\r\n", []string{"link"}},
		{"DCS stripped", "a\x1bPpayload\x1b\\b\r\n", []string{"ab"}},
		{"CSI cursor and erase stripped", "a\x1b[2J\x1b[1;1H\x1b[Kb\r\n", []string{"ab"}},
		{"DEC private mode stripped", "a\x1b[?25lb\x1b[?25h\r\n", []string{"ab"}},
		{"plain text and newlines kept", "line1\nline2\r\n", []string{"line1", "line2"}},
	})
}

func TestProcessTerminalOutput_EscapeSplitAcrossReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		reads []string
		want  []string
	}{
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

func TestProcessTerminalOutput_EraseLineStripped(t *testing.T) {
	t.Parallel()

	proc := processTestReads("before\x1b[Kafter\r\n")
	assertLines(t, proc.output, []string{"beforeafter"})
}

func TestProcessTerminalOutput_EmptyInput(t *testing.T) {
	t.Parallel()

	proc := processTestReads("")
	assertLines(t, proc.output, nil)

	proc.process([]byte("\x1b[K"))
	assertLines(t, proc.output, nil)
}

func TestProcessTerminalOutput_BareNewlineWithinFirstSegment(t *testing.T) {
	t.Parallel()

	proc := processTestReads("line1\nline2")
	assertLines(t, proc.output, []string{"line1", "line2"})
}

func TestProcessTerminalOutput_AppendToLastLine(t *testing.T) {
	t.Parallel()

	proc := processTestReads("hello", " world")
	assertLines(t, proc.output, []string{"hello world"})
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
	raw := []byte(
		"\x1b[?25l\r\x1b[0m\x1b[K\r\x1b[K" +
			"\x1b[35;1mwarning:\x1b[0m Git tree '/home/krumpy-miha/repos/personal/infrastructure' is dirty\x1b[0m\r\n" +
			"\revaluating derivation 'git+file:///home/krumpy-miha/repos/personal/infrastructure#nixosConfigurations.personal-workstation.config.system.build.toplevel'\x1b[0m\x1b[K\r" + //nolint:lll
			"\x1b[K\x1b[?25h/nix/store/5wnyk59dnz2mf9k5mclg1bhk68i2whbp-nixos-system-personal-workstation-26.11.20260719.241313f\r\n",
	)
	want := []string{
		"\x1b[35;1mwarning:\x1b[0m Git tree '/home/krumpy-miha/repos/personal/infrastructure' is dirty\x1b[0m",
		"/nix/store/5wnyk59dnz2mf9k5mclg1bhk68i2whbp-nixos-system-personal-workstation-26.11.20260719.241313f",
	}

	t.Run("single read", func(t *testing.T) {
		t.Parallel()

		proc := processTestReads()
		proc.process(raw)
		assertLines(t, proc.output, want)
	})

	t.Run("split after ANSI-only segment", func(t *testing.T) {
		t.Parallel()

		// Split point: after \x1b[?25h, before /nix/store/...
		// This is the exact boundary that triggered the original bug.
		splitAt := bytes.Index(raw, []byte("\x1b[?25h")) + len("\x1b[?25h")

		proc := processTestReads()
		proc.process(raw[:splitAt])
		proc.process(raw[splitAt:])
		assertLines(t, proc.output, want)
	})

	t.Run("chunked reads", func(t *testing.T) {
		t.Parallel()

		proc := processTestReads()

		chunkSize := 15
		for i := 0; i < len(raw); i += chunkSize {
			end := min(i+chunkSize, len(raw))
			proc.process(raw[i:end])
		}

		require.GreaterOrEqual(t, proc.output.Len(), 2)
		assert.Contains(t, string(proc.output.Line(0)), "warning:")
		assert.Contains(t, string(proc.output.Line(1)), "/nix/store/")
		assert.NotContains(t, string(proc.output.Line(1)), "evaluating derivation",
			"progress line must be overwritten, not retained")
	})
}

func TestProcessTerminalOutput_CrossReadPendingNewlineCR(t *testing.T) {
	t.Parallel()

	proc := processTestReads("line1\r\n")
	assert.Equal(t, cursorOnNewLine, proc.cursor)

	proc.process([]byte("\rline2\r\n"))
	assertLines(t, proc.output, []string{"line1", "line2"})
}

func TestProcessTerminalOutput_NixErrorOverwrite(t *testing.T) {
	t.Parallel()

	proc := processTestReads("[0/1 built] building foo\x1b[0m\x1b[K\r")
	assert.Equal(t, cursorAtColZero, proc.cursor, "progress line ends with \\r")

	proc.process([]byte("\x1b[K\x1b[31;1merror:\x1b[0m hash mismatch\r\n"))
	assertLines(t, proc.output, []string{"\x1b[31;1merror:\x1b[0m hash mismatch"})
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

func TestProcessTerminalOutput_NixErrorFollowedByProgress(t *testing.T) {
	t.Parallel()

	proc := processTestReads("            got:    sha256-cafebabe\x1b[0m\x1b[0m\r\n")
	assert.Equal(t, cursorOnNewLine, proc.cursor)

	proc.process([]byte("\r[8/835 built (1 failed)] building rust\x1b[0m\x1b[K\r"))
	assertLines(t, proc.output, []string{
		"            got:    sha256-cafebabe\x1b[0m\x1b[0m",
		"[8/835 built (1 failed)] building rust\x1b[0m",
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

	proc := processTestReads()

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

	chunkSize := 15
	for i := 0; i < len(raw); i += chunkSize {
		end := min(i+chunkSize, len(raw))

		proc.process(raw[i:end])
	}

	proc.finish()

	require.GreaterOrEqual(t, proc.output.Len(), 2)
	assert.Contains(t, string(proc.output.Line(0)), "warning:", "warning must survive chunked reads")
	assert.Contains(t, string(proc.output.Line(1)), "error:", "error must follow warning")
}

func TestTerminalProcessor_Finish(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		reads []string
		want  []string
	}{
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
		{"simple backspace", "abc\b\b\bdone\n", []string{"done"}},
		{
			"progress pattern with done",
			"Allocating group tables:  0/80\b\b\b\b\b     \b\b\b\b\bdone                            \n",
			[]string{"Allocating group tables: done                            "},
		},
		{
			"backspace across combined content",
			"Creating filesystem with 2620672 4k blocks and 655360 inodes\n\t32768, 98304\n",
			[]string{
				"Creating filesystem with 2620672 4k blocks and 655360 inodes",
				"    32768, 98304",
			},
		},
		{"backspace with carriage return", "first\rsecond\b\bdone\n", []string{"secodone"}},
		{"backspace at start of segment", "\b\ba\n", []string{"a"}},
		{"backspace erasing everything", "abc\b\b\b\n", nil},
		{
			"multiple progress lines with backspaces",
			"Discarding device blocks:       0/2620672" +
				"\b\b\b\b\b\b\b\b\b\b\b\b\b\b\b               " +
				"\b\b\b\b\b\b\b\b\b\b\b\b\b\b\bdone                            \n",
			[]string{"Discarding device blocks: done                            "},
		},
		{"no backspaces", "normal line\n", []string{"normal line"}},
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
		{"simple tab", "\t32768\n", []string{"    32768"}},
		{"tab mid line", "hello\tworld\n", []string{"hello    world"}},
		{"multiple tabs", "a\tb\tc\n", []string{"a    b    c"}},
		{"tab at start", "\tdone\n", []string{"    done"}},
		{"no tabs", "plain text\n", []string{"plain text"}},
		{"tab with backspaces", "0/80\b\b\t\bdone\n", []string{"0/   done"}},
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
	input string
	want  []string
}

func runTerminalReadCases(t *testing.T, tests []terminalReadCase) {
	t.Helper()

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			proc := processTestReads(test.input)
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
