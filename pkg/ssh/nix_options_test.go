package ssh

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/nixver"
)

func TestSplitNixSSHArgs(t *testing.T) {
	t.Parallel()

	const quoted = "\t" + `-F"my dir"/'x"y' -o "ProxyCommand=literal \q \$HOME \` + "`" + `\"" bare\ word '' end\` + "\r\n"

	wantShell := []string{"-Fmy dir/x\"y", "-o", "ProxyCommand=literal \\q $HOME `\"", "bare word", "", "end\r\n"}
	wantLiteral := []string{`-F"my`, `dir"/'x"y'`, "-o", `"ProxyCommand=literal`, `\q`, `\$HOME`, "\\`\\\"\"", `bare\`, "word", "''", `end\`}

	for _, tt := range []struct {
		name string
		info nixver.Info
		want []string
	}{
		{"modern Nix", *nixver.ParseNixVersion("nix (Nix) 2.26.0"), wantShell},
		{"legacy Nix", *nixver.ParseNixVersion("nix (Nix) 2.25.9"), wantLiteral},
		{"legacy Nix with zero minor", *nixver.ParseNixVersion("nix (Nix) 2.0"), wantLiteral},
		{"Lix", *nixver.ParseNixVersion("nix (Lix, like Nix) 2.94.0"), wantLiteral},
		{"unknown version", *nixver.ParseNixVersion("unrecognized version output"), wantShell},
		{"unknown minor", *nixver.ParseNixVersion("nix (Nix) 2.invalid"), wantShell},
		{"no version", nixver.Info{}, wantShell},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args, err := splitNixSSHArgs(quoted, tt.info)
			require.NoError(t, err)
			require.Equal(t, tt.want, args)
		})
	}
}

func TestSplitNixSSHArgs_UnquotedTrailingEscape(t *testing.T) {
	t.Parallel()

	args, err := splitNixSSHArgs(`-F file\ `+` \`, nixver.Info{})
	require.NoError(t, err)
	require.Equal(t, []string{"-F", "file "}, args)
}

func TestSplitNixSSHArgs_UnterminatedQuoteDoesNotRevealValue(t *testing.T) {
	t.Parallel()

	for _, value := range []string{`-F 'sensitive-path`, `-F "sensitive-path\`} {
		args, err := splitNixSSHArgs(value, nixver.Info{})
		require.Error(t, err)
		require.NotContains(t, err.Error(), "sensitive-path")
		require.Nil(t, args)
	}
}

func TestJoinNixSSHArgs_ModernRoundTrip(t *testing.T) {
	t.Parallel()

	info := *nixver.ParseNixVersion("nix (Nix) 2.26.0")
	want := []string{"-F", "relative dir/\"two\" and O'Brien\\file.conf", "-o", "ProxyCommand=literal $(placeholder) $HOME", "", "a\tb\r\n"}

	value, err := joinNixSSHArgs(want, info)
	require.NoError(t, err)

	args, err := splitNixSSHArgs(value, info)
	require.NoError(t, err)
	require.Equal(t, want, args)
}

func TestJoinNixSSHArgs_Legacy(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"nix (Nix) 2.25.0", "nix (Lix, like Nix) 2.94.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()

			info := *nixver.ParseNixVersion(version)
			want := []string{"-F", "a\u00a0b\v" + `'"\file`}

			value, err := joinNixSSHArgs(want, info)
			require.NoError(t, err)
			require.Equal(t, "-F a\u00a0b\v"+`'"\file`, value)

			args, err := splitNixSSHArgs(value, info)
			require.NoError(t, err)
			require.Equal(t, want, args)

			for _, bad := range []string{"", "private path", "private\tpath", "private\rpath", "private\npath"} {
				result, joinErr := joinNixSSHArgs([]string{"-F", bad}, info)
				require.Error(t, joinErr)
				require.NotContains(t, joinErr.Error(), "private")
				require.Empty(t, result)
			}
		})
	}
}

func TestScanSSHArgs_ConfigFile(t *testing.T) {
	t.Parallel()

	const configPath = `relative dir/"quoted" and O'Brien`

	testSSHArgScans(t, []sshArgScanCase{
		{
			name: "default",
		},
		{
			name: "last attached config in a cluster wins",
			args: []string{"-F", "first", "-vvF" + configPath, "-q"},
			want: sshArgScan{configFile: configPath},
		},
		{
			name: "last separate config normalizes none",
			args: []string{"-Ffirst", "-vF", "NoNe"},
			want: sshArgScan{configFile: "none"},
		},
		{
			name: "only the literal none disables files",
			args: []string{"-F", "./NoNe"},
			want: sshArgScan{configFile: "./NoNe"},
		},
		{
			name: "earlier empty config is superseded",
			args: []string{"-F", "", "-Fsecond"},
			want: sshArgScan{configFile: "second"},
		},
		{
			name: "known operands are not interpreted as flags",
			args: []string{"-Freal", "-i", "-Fidentity", "-qJ-Fjump", "-o", "-F", "-Q", "-Fquery", "-P", "--"},
			want: sshArgScan{configFile: "real"},
		},
	})
}

func TestScanSSHArgs_EndpointOverride(t *testing.T) {
	t.Parallel()

	testSSHArgScans(t, []sshArgScanCase{
		{
			name: "host name equals syntax and case",
			args: []string{"-voHoStNaMe = example.test"},
			want: sshArgScan{overridesEndpoint: true},
		},
		{
			name: "quoted user keyword",
			args: []string{"-o", ` "USER" deploy`},
			want: sshArgScan{overridesEndpoint: true},
		},
		{
			name: "port keyword followed by whitespace",
			args: []string{"-o", "\t PoRt\t2222"},
			want: sshArgScan{overridesEndpoint: true},
		},
		{
			name: "attached port switch",
			args: []string{"-p2222", "-oHostKeyAlias=alias"},
			want: sshArgScan{overridesEndpoint: true},
		},
		{
			name: "separate login switch",
			args: []string{"-l", "deploy"},
			want: sshArgScan{overridesEndpoint: true},
		},
		{
			name: "host key alias and proxy command are not endpoint overrides",
			args: []string{"-o", "HostKeyAlias=alternate", "-o", "ProxyCommand=literal HostName=placeholder -F fake"},
		},
	})
}

type sshArgScanCase struct {
	name string
	args []string
	want sshArgScan
}

func testSSHArgScans(t *testing.T, cases []sshArgScanCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := scanSSHArgs(tt.args)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestScanSSHArgs_RejectsMalformedFlagsWithoutRevealingValues(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"-q", "private-host"},
		{"-"},
		{"--", "private-host"},
		{"-F", ""},
		{"-Fprivate-path", "-vF"},
		{"-o"},
		{"-i"},
	} {
		got, err := scanSSHArgs(args)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
		require.Zero(t, got)
	}
}
