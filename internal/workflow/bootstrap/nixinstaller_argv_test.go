package bootstrap

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/urlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fetchNixInstallerCase struct {
	name      string
	curlFlags []string
	source    string
	wantXfer  string
	wantErrIs error
}

// The staged fetch creates a unique private directory, transfers into it,
// then marks the staged file executable: an https URL is downloaded with curl
// (resume flags stripped), a local path is transferred with rsync.
func TestFetchNixInstaller_Argv(t *testing.T) {
	t.Parallel()

	tests := []fetchNixInstallerCase{
		{
			name:     "url fetched with the default curl flags",
			source:   "https://install.determinate.systems/nix",
			wantXfer: "curl --fail -# -L --proto =https --proto-redir =https https://install.determinate.systems/nix -o ",
		},
		{
			name:     "local shebang script source transferred",
			source:   "./nix-installer.sh",
			wantXfer: "rsync -rcEx --mkpath --perms --chmod=D700,F700 ./nix-installer.sh ",
		},
		{
			name:     "local installer binary source transferred",
			source:   "./nix-installer",
			wantXfer: "rsync -rcEx --mkpath --perms --chmod=D700,F700 ./nix-installer ",
		},
		{
			name:      "url fetched with the configured curl flags",
			curlFlags: []string{"-fsSL"},
			source:    "https://install.determinate.systems/nix",
			wantXfer:  "curl -fsSL --proto =https --proto-redir =https https://install.determinate.systems/nix -o ",
		},
		{
			name:      "configured resume flags are stripped for a fresh file",
			curlFlags: []string{"--fail", "-#", "-L", "-C", "-"},
			source:    "https://install.determinate.systems/nix",
			wantXfer:  "curl --fail -# -L --proto =https --proto-redir =https https://install.determinate.systems/nix -o ",
		},
		{
			name:      "plain http source rejected",
			source:    "http://install.determinate.systems/nix",
			wantErrIs: urlx.ErrInsecureURLScheme,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertFetchNixInstallerArgv(t, tt)
		})
	}
}

func assertFetchNixInstallerArgv(t *testing.T, tt fetchNixInstallerCase) {
	t.Helper()

	mach, exc, phaseLog := dryBootstrap(t, true)
	if tt.curlFlags != nil {
		mach.Bootstrap.Nix.CurlDefaultFlags = tt.curlFlags
	}

	installerPath, err := fetchNixInstaller(exc, mach, tt.source)

	if tt.wantErrIs != nil {
		require.ErrorIs(t, err, tt.wantErrIs)
		assert.Empty(t, installerPath)
		lines := testutil.CommandLines(t, phaseLog)
		require.Len(t, lines, 2, "an insecure source reaches only directory creation and cleanup")
		dir, ok := strings.CutPrefix(lines[0], "install -d -m 700 -o kexec-user ")
		require.True(t, ok)
		assert.True(t, strings.HasPrefix(dir, "/tmp/panix-installer-"), dir)
		assert.Equal(t, "rm -rf -- "+dir, lines[1], "the rejected source's staging directory is removed")

		return
	}

	require.NoError(t, err)

	stagingDir := path.Dir(installerPath)
	assert.True(t, strings.HasPrefix(stagingDir, "/tmp/panix-installer-"), installerPath)
	assert.Equal(t, "installer", path.Base(installerPath))

	lines := testutil.CommandLines(t, phaseLog)
	require.Len(t, lines, 3)
	assert.Equal(t, "install -d -m 700 -o kexec-user "+stagingDir, lines[0])
	assert.Equal(t, tt.wantXfer+installerPath, lines[1])
	assert.Equal(t, "chmod +x "+installerPath, lines[2])

	assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/panix-nix-installer")
	assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/kexec")
}

// The installer runs elevated (it writes the nix store and profiles
// system-wide) and its args fully replace the defaults.
func TestRunNixInstaller_Argv(t *testing.T) {
	t.Parallel()

	const installerPath = "/tmp/panix-installer-test/installer"

	tests := []struct {
		name   string
		isRoot bool
		args   []string
		want   string
	}{
		{
			name:   "non-root default args: sudo prefix",
			isRoot: false,
			want:   "sudo " + installerPath + " install --no-confirm",
		},
		{
			name:   "root default args: bare command",
			isRoot: true,
			want:   installerPath + " install --no-confirm",
		},
		{
			name:   "custom args fully replace defaults",
			isRoot: false,
			args:   []string{"install", "--extra-flag"},
			want:   "sudo " + installerPath + " install --extra-flag",
		},
		{
			name:   "explicit empty args run the bare installer",
			isRoot: true,
			args:   []string{},
			want:   installerPath,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog := dryBootstrap(t, tt.isRoot)
			if tt.args != nil {
				mach.Bootstrap.Nix.Args = tt.args
			}

			require.NoError(t, runNixInstaller(exc, mach, installerPath))

			assert.Equal(t, tt.want, testutil.LastCommandLine(t, phaseLog))
		})
	}
}

const dumpBootstrapArgv = "printf '%s\\n' \"$@\"\n"

func stubBootstrapCommands(t *testing.T, scripts map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	for name, body := range scripts {
		//nolint:gosec // the test stub needs the executable bit
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o700))
	}

	t.Setenv("PATH", dir)

	return dir
}

func realBootstrap(t *testing.T, mach *machine.Machine) (*executioner.Executioner, *phaselogs.PhaseLog) {
	t.Helper()

	phaseLog := phaselogs.NewPhaseLog()
	exc := executioner.NewExecutioner(executioner.ExecutionerConf{
		Ctx:          t.Context(),
		Timeout:      5 * time.Second,
		Machine:      mach,
		Phase:        phase.Bootstrap,
		PhaseLog:     phaseLog,
		OnUpdateHook: func() {},
	})

	return exc, phaseLog
}

// Exercise the real transport without downloading, installing or rebooting.
//
//nolint:paralleltest // stubbing tar requires changing PATH
func TestBootstrap_StockInstallerAndTarArgv(t *testing.T) {
	dir := stubBootstrapCommands(t, map[string]string{"installer": dumpBootstrapArgv, "tar": dumpBootstrapArgv})
	installer := filepath.Join(dir, "installer")
	mach := newKexecMachine(t, true)
	require.Equal(t, []string{"tar"}, mach.Bootstrap.Kexec.TarCommand)
	exc, phaseLog := realBootstrap(t, mach)

	require.NoError(t, runNixInstaller(exc, mach, installer))

	installLog, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, "install\n--no-confirm", strings.TrimSpace(installLog.Output.String()))

	staging := filepath.Join(dir, "kexec staging")
	require.NoError(t, extractKexecTarball(exc, mach, "image.tar.gz", filepath.Join(staging, "kexec.tar")))

	tarLog, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, []string{"-xzf", filepath.Join(staging, "kexec.tar"), "-C", staging},
		strings.Split(strings.TrimSpace(tarLog.Output.String()), "\n"))
}

// The runner never inspects the staged file: a shebang shell script source
// and an installer binary source (e.g. the nix-installer release binary)
// produce the identical run argv. The kernel runs the script via its shebang
// and the binary natively. The whole flow uses one unique staging dir and
// cleans it up.
func TestInstallNix_SourceKindDoesNotChangeRunArgv(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		source string
	}{
		{name: "shebang shell script source", source: "./nix-installer.sh"},
		{name: "elf installer binary source", source: "./nix-installer"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog := dryBootstrap(t, true)
			mach.Bootstrap.Nix.URL = tt.source

			require.NoError(t, installNix(exc, mach))

			lines := testutil.CommandLines(t, phaseLog)
			require.Len(t, lines, 6)

			stagingDir := path.Dir(strings.TrimPrefix(lines[2], "chmod +x "))
			installerPath := path.Join(stagingDir, "installer")

			assert.Equal(t, "install -d -m 700 -o kexec-user "+stagingDir, lines[0])
			assert.Equal(t, "chmod +x "+installerPath, lines[2])
			assert.Equal(t, installerPath+" install --no-confirm", lines[3],
				"the run argv must not depend on the source kind")
			assert.Contains(t, lines[4], "exec nix --version")
			assert.Equal(t, "rm -rf -- "+stagingDir, lines[5], "the per-run staging dir must be cleaned up")

			assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/panix-nix-installer")
			assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/kexec")
		})
	}
}

// Verification is the shared nix probe: it runs `nix --version` and refreshes
// MetaInspect.NixAvailable for the later phases and skip decisions.
func TestVerifyNixInstallation_RefreshesNixAvailable(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog := dryBootstrap(t, true)

	require.NoError(t, verifyNixInstallation(exc, mach))

	assert.Contains(t, testutil.LastCommandLine(t, phaseLog), "exec nix --version")
	assert.True(t, mach.MetaInspect.Load().NixAvailable)
}
