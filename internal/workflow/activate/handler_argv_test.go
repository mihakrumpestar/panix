package activate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newActivateMachine opts out of reboot unless a test explicitly enables it.
func newActivateMachine(t *testing.T, isRoot bool) *machine.Machine {
	t.Helper()

	mach := testutil.NewLocalMachine(t, isRoot)
	mach.Bootstrap.DisableAutomaticReboot = true

	return mach
}

func dryActivation(t *testing.T, isRoot bool) (*machine.Machine, *executioner.Executioner, *phaselogs.PhaseLog, *nix.NixConfig) {
	t.Helper()

	mach := newActivateMachine(t, isRoot)
	exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Activate)

	return mach, exc, phaseLog, testutil.NewNixConfig()
}

// MaybeSudo prefix for a non-root SSH user, none for root; the env(1)
// argv rides inside the prefix so variables survive sudo's env_reset.
func TestExecuteBootstrap_NixosInstallElevation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		isRoot bool
		want   string
	}{
		{
			name:   "non-root SSH user: sudo prefix, env argv inside",
			isRoot: false,
			want:   "sudo env NIXOS_INSTALL_ENV=test nixos-install --no-root-passwd --no-channel-copy --system /nix/store/closure --root /mnt",
		},
		{
			name:   "root SSH user: bare command",
			isRoot: true,
			want:   "env NIXOS_INSTALL_ENV=test nixos-install --no-root-passwd --no-channel-copy --system /nix/store/closure --root /mnt",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, tt.isRoot)
			nixCfg.Env = map[string]string{"NIXOS_INSTALL_ENV": "test"}

			require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

			assert.Equal(t, tt.want, testutil.LastCommandLine(t, phaseLog))
		})
	}
}

// nixos-install accepts a command prefix override, and a configured executable
// path is used verbatim, without a PATH lookup.
func TestExecuteBootstrap_NixosInstallCommandOverride(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixosInstallCommand = []string{"/run/wrappers/bin/nixos-install", "--verbose"}

	require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

	assert.Equal(t, "/run/wrappers/bin/nixos-install --verbose "+
		"--no-root-passwd --no-channel-copy --system /nix/store/closure --root /mnt",
		testutil.LastCommandLine(t, phaseLog))
}

// The system closure and target root are configured flag values now, so a
// replacement installer can order them as its own CLI expects. The built-in
// default keeps the shape the readback expects.
func TestExecuteBootstrap_NixosInstallDefaultFlags(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixosInstallDefaultFlags = []string{"--root", "/mnt", "--system", "$PANIX_CLOSURE", "--no-channel-copy"}

	require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

	assert.Equal(t, "nixos-install --root /mnt --system /nix/store/closure --no-channel-copy",
		testutil.LastCommandLine(t, phaseLog))
}

// The built-in installer must receive the closure panix built. Dropping it sends
// nixos-install to whatever it finds in the target's /etc/nixos, and the mistake
// would only surface after the disk was written.
func TestExecuteBootstrap_DefaultFlagsWithoutClosureRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		flags []string
	}{
		{name: "empty list", flags: []string{}},
		{name: "flags without the closure", flags: []string{"--no-root-passwd", "--no-channel-copy"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, true)
			nixCfg.NixosInstallDefaultFlags = tt.flags

			err := executeBootstrap(exc, mach, nixCfg, "/nix/store/closure")

			require.Error(t, err)
			assert.Contains(t, err.Error(), "dropped the built closure")
			assert.Empty(t, testutil.CommandLines(t, phaseLog), "the install must not run at all")
		})
	}
}

// A replacement installer defines its own operands, so the build-method guard
// only applies to the built-in nixos-install.
func TestExecuteBootstrap_ReplacementInstallerNeedsNoBuildMethodFlag(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixosInstallCommand = []string{"/run/wrappers/bin/nixos-install-ng"}
	nixCfg.NixosInstallDefaultFlags = []string{}

	require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

	assert.Equal(t, "/run/wrappers/bin/nixos-install-ng", testutil.LastCommandLine(t, phaseLog))
}

// A flag list referencing a value this step does not supply fails before
// anything runs, naming the field.
func TestExecuteBootstrap_UnavailableRuntimeVariableFails(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixosInstallDefaultFlags = []string{"--system", "$PANIX_PROFILE_PATH"}

	err := executeBootstrap(exc, mach, nixCfg, "/nix/store/closure")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "nixos_install_default_flags")
	assert.Contains(t, err.Error(), "PANIX_PROFILE_PATH")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}

// The readback comparison is the guard that keeps a no-op installer from
// reaching the reboot, so pin it directly: a dry run never runs the readback's
// OnSuccess.
func TestRequireInstalledClosure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		installed string
		wantErr   bool
	}{
		{name: "matching closure", installed: "/nix/store/closure"},
		{name: "different closure", installed: "/nix/store/other", wantErr: true},
		{name: "empty readback", installed: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := requireInstalledClosure(installedSystemProfile, tt.installed, "/nix/store/closure")

			if !tt.wantErr {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "refusing to reboot")
		})
	}
}

// A non-root SSH user needs elevation to read a root-owned profile link.
func TestVerifyInstalledSystem_Elevation(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, _ := dryActivation(t, false)

	require.NoError(t, verifyInstalledSystem(exc, mach, installedSystemProfile, "/nix/store/dry-run-closure"))

	assert.Equal(t, "sudo readlink -f /mnt/nix/var/nix/profiles/system", testutil.LastCommandLine(t, phaseLog))
}

// An absent or empty command prefix still falls back at runtime. The flags
// remain exactly as configured.
func TestNixosInstallArgv_ZeroLengthPrefixFallsBackToStock(t *testing.T) {
	t.Parallel()

	exc, _ := testutil.NewDryRunExecutioner(t, newActivateMachine(t, true), phase.Activate)

	for _, prefix := range [][]string{nil, {}} {
		nixCfg := &nix.NixConfig{
			NixosInstallCommand:      prefix,
			NixosInstallDefaultFlags: []string{"--system", "$PANIX_CLOSURE"},
		}

		argv, _, err := nixosInstallArgv(exc, nixCfg, "/nix/store/closure")

		require.NoError(t, err)
		assert.Equal(t, []string{"nixos-install", "--system", "/nix/store/closure"}, argv)
	}
}

//nolint:paralleltest // The subtests share the process-wide PATH fixture.
func TestNixosInstallArgv_UsesEffectivePATHForLookup(t *testing.T) {
	const installer = "panix-test-install"

	targetBin := t.TempDir()
	globalBin := t.TempDir()
	installerBin := filepath.Join(t.TempDir(), "installer's $bin")
	require.NoError(t, os.MkdirAll(installerBin, 0o700))

	for _, bin := range []string{targetBin, globalBin, installerBin} {
		//nolint:gosec // test-owned stub, only looked up, never executed
		require.NoError(t, os.WriteFile(filepath.Join(bin, installer), []byte("#!/bin/sh\nexit 0\n"), 0o700))
	}

	t.Setenv("PATH", targetBin+":"+os.Getenv("PATH"))

	for _, tt := range []struct {
		name            string
		env, installEnv map[string]string
		wantArgv        []string
	}{
		{
			name:     "unset inherits target PATH",
			wantArgv: []string{filepath.Join(targetBin, installer)},
		},
		{
			name:     "global PATH",
			env:      map[string]string{"PATH": globalBin},
			wantArgv: []string{"env", "PATH=" + globalBin, filepath.Join(globalBin, installer)},
		},
		{
			name:       "installer PATH overrides global PATH",
			env:        map[string]string{"PATH": globalBin},
			installEnv: map[string]string{"PATH": installerBin, "PANIX_INSTALL_ONLY": "installer value"},
			wantArgv:   []string{"env", "PANIX_INSTALL_ONLY=installer value", "PATH=" + installerBin, filepath.Join(installerBin, installer)},
		},
		{
			name:       "empty installer PATH overrides global PATH",
			env:        map[string]string{"PATH": globalBin},
			installEnv: map[string]string{"PATH": ""},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			exc, phaseLog := realActivation(t, newActivateMachine(t, true))
			nixCfg := &nix.NixConfig{
				NixosInstallCommand: []string{installer},
				Env:                 tt.env,
				NixosInstallEnv:     tt.installEnv,
			}

			installArgv, label, err := nixosInstallArgv(exc, nixCfg, "/nix/store/closure")
			if tt.wantArgv == nil {
				require.ErrorContains(t, err, "not found on PATH on the target")

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantArgv, installArgv)
			assert.Equal(t, installer, label)
			assert.NotContains(t, testutil.LastCommandLine(t, phaseLog), "PANIX_INSTALL_ONLY")
		})
	}
}

// A wrapper prefix still runs the built-in installer, so the closure guard has to
// see through it: env(1) and sudo-style prefixes put nixos-install at any index.
func TestExecuteBootstrap_ClosureGuardSeesThroughWrapper(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixosInstallCommand = []string{"env", "NIX_CONFIG=experimental-features = nix-command", "nixos-install"}
	nixCfg.NixosInstallDefaultFlags = []string{}

	err := executeBootstrap(exc, mach, nixCfg, "/nix/store/closure")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "dropped the built closure")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}

func TestExecuteBootstrap_ExtraFlagsAndEnvReachInstaller(t *testing.T) {
	bin := t.TempDir()

	scripts := map[string]string{
		"sudo":          "unset PANIX_TEST\nexec \"$@\"\n",
		"env":           "export \"$1\"\nshift\nexec \"$@\"\n",
		"nixos-install": "printf '%s\\n' \"$PANIX_TEST\" \"$@\"\n",
	}
	for name, body := range scripts {
		//nolint:gosec // only test-owned, harmless stub executables
		require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o700))
	}

	t.Setenv("PATH", bin)

	mach := newActivateMachine(t, false)
	exc, phaseLog := realActivation(t, mach)
	nixCfg := testutil.NewNixConfig()
	nixCfg.NixosInstallCommand = []string{filepath.Join(bin, "nixos-install"), "--verbose"}
	nixCfg.NixosInstallDefaultFlags = []string{"--root", "/mnt"}
	nixCfg.NixosInstallFlags = []string{"--system", "/nix/store/closure"}
	nixCfg.Env = map[string]string{"PANIX_TEST": "global"}
	nixCfg.NixosInstallEnv = map[string]string{"PANIX_TEST": "installer value"}

	require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

	installed, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, []string{"installer value", "--verbose", "--root", "/mnt", "--system", "/nix/store/closure"},
		strings.Split(strings.TrimSpace(installed.Output.String()), "\n"))
}

func TestExecuteBootstrap_RebootWaitsOnlyForProvisionedHooks(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		provisioned []attributes.HookCommand
		wantWait    bool
	}{
		{"no provisioned hooks", nil, false},
		{"hooks require the regular connection", []attributes.HookCommand{"echo provisioned"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, true)
			mach.Bootstrap.DisableAutomaticReboot = false
			mach.Bootstrap.SSH = mach.SSH
			mach.Bootstrap.PostBootstrapProvisionedHooks = tt.provisioned
			mach.State.Store(&machine.State{ActiveSSH: machine.SSHTypeBootstrap})

			require.NoError(t, executeBootstrap(exc, mach, nixCfg, "/nix/store/closure"))

			want := []string{"resolve nixos-install", "nixos-install", "verify installed system", "reboot"}
			activeSSH := machine.SSHTypeBootstrap

			if tt.wantWait {
				want = append(want, "wait for disconnect", "wait for reconnect", "post bootstrap provisioned hook 1")
				activeSSH = machine.SSHTypeRegular
			}

			assert.Equal(t, want, commandDescriptions(t, phaseLog))
			assert.Equal(t, activeSSH, mach.State.Load().ActiveSSH)
		})
	}
}

// reboot goes through ssh, and the host can go down before ssh delivers the
// remote exit status: ssh then reports its own connection-lost status. That is
// the expected outcome of a reboot, not a failure.
func TestIsSSHDisconnect(t *testing.T) {
	t.Parallel()

	exitWith := func(code string) error {
		//nolint:gosec // code is a test table constant
		return exec.CommandContext(context.Background(), "sh", "-c", "exit "+code).Run()
	}

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "ssh connection-lost status", err: exitWith("255"), want: true},
		{name: "wrapped connection-lost status", err: errors.Wrap(exitWith("255"), "command failed"), want: true},
		{name: "remote command failure", err: exitWith("1")},
		{name: "command could not start", err: &exec.Error{Name: "ssh", Err: exec.ErrNotFound}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, isSSHDisconnect(tt.err))
		})
	}
}
