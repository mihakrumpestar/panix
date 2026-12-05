package inspect

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func realInspectExecutioner(t *testing.T, mach *machine.Machine) (*executioner.Executioner, *phaselogs.PhaseLog) {
	t.Helper()

	return testutil.NewRealExecutioner(t, mach, phase.Inspect)
}

// stubExecutables writes fake commands into a fresh temp dir and prepends it
// to PATH, so the local PTY transport executes the stubs instead of the real
// tools.
func stubExecutables(t *testing.T, scripts map[string]string) {
	t.Helper()

	dir := t.TempDir()

	for name, script := range scripts {
		//nolint:gosec // the stub must be executable to be found on PATH
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700))
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The real uname -s probe trims its result and rejects an empty answer.
//
//nolint:paralleltest // t.Setenv forbids parallel tests
func TestDetectOS_StoresOSFamily(t *testing.T) {
	for _, tt := range []struct {
		name     string
		unameOut string
		wantOS   string
	}{
		{"darwin host", "Darwin\n", "Darwin"},
		{"linux host", "Linux\n", "Linux"},
		{"empty output fails closed", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubExecutables(t, map[string]string{
				"uname": "#!/bin/sh\n[ \"$#:$1\" = '1:-s' ] || exit 73\nprintf '%s' '" + tt.unameOut + "'\n",
			})

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)

			err := detectOS(exc, mach)
			if tt.wantOS == "" {
				require.ErrorIs(t, err, ErrOSOutputEmpty)
			} else {
				require.NoError(t, err)
			}

			mi := mach.MetaInspect.Load()
			require.NotNil(t, mi)
			assert.Equal(t, tt.wantOS, mi.OS.String())
			assert.Equal(t, []string{"uname -s"}, testutil.CommandLines(t, phaseLog))
		})
	}
}

// TestDetectOS_DryRunStoresPlaceholder pins the dry-run path: the uname -s
// command is recorded but the OS family gets the DRY_RUN placeholder.
func TestDetectOS_DryRunStoresPlaceholder(t *testing.T) {
	t.Parallel()

	mach := newSkipTestMachine(t, false, "")
	exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

	require.NoError(t, detectOS(exc, mach))

	mi := mach.MetaInspect.Load()
	require.NotNil(t, mi)
	assert.Equal(t, "DRY_RUN", mi.OS.String())
	assert.Equal(t, []string{"uname -s"}, testutil.CommandLines(t, phaseLog))
}

// TestDetectOSVersion_Darwin pins the macOS pipeline end to end: detectOS
// stores Darwin from uname -s, then detectOSVersion reports the product
// version through sw_vers instead of parsing /etc/os-release.
//
//nolint:paralleltest // t.Setenv forbids parallel tests
func TestDetectOSVersion_Darwin(t *testing.T) {
	for _, tt := range []struct {
		name, productVersion, want string
	}{
		{"product version", "14.5\n", "macOS 14.5"},
		{"empty product version fails closed", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubExecutables(t, map[string]string{
				"uname":   "#!/bin/sh\n[ \"$#:$1\" = '1:-s' ] || exit 73\necho Darwin\n",
				"sw_vers": "#!/bin/sh\n[ \"$#:$1\" = '1:-productVersion' ] || exit 73\nprintf '%s' '" + tt.productVersion + "'\n",
			})

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)
			require.NoError(t, detectOS(exc, mach))

			err := detectOSVersion(exc, mach)
			if tt.want == "" {
				require.ErrorIs(t, err, ErrMacOSVersionEmpty)
			} else {
				require.NoError(t, err)
			}

			mi := mach.MetaInspect.Load()
			require.NotNil(t, mi)
			assert.Equal(t, tt.want, mi.OSVersion.String())
			assert.Equal(t, []string{"uname -s", "sw_vers -productVersion"}, testutil.CommandLines(t, phaseLog))
		})
	}
}

//nolint:paralleltest // t.Setenv forbids parallel tests
func TestDetectOSVersion_LinuxVersionKeyPrecedence(t *testing.T) {
	const previousVersion = "previous version"

	for _, tt := range []struct {
		name, releaseOutput, want string
	}{
		{"VERSION wins", "VERSION=1\nPRETTY_NAME=other\n", "1"},
		{"empty VERSION still wins", "VERSION=\nPRETTY_NAME=other\n", ""},
		{"PRETTY_NAME when VERSION is absent", "PRETTY_NAME=other\n", "other"},
		{"neither key leaves metadata alone", "ID=example\n", previousVersion},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubExecutables(t, map[string]string{
				"cat": "#!/bin/sh\n[ \"$#:$1\" = '1:/etc/os-release' ] || exit 73\nprintf '%s' '" + tt.releaseOutput + "'\n",
			})

			mach := newSkipTestMachine(t, false, "")
			mach.MetaInspect.Update(func(mi *machine.MetaInspect) {
				mi.OS = stringbyte.StringByte("Linux")
				mi.OSVersion = stringbyte.StringByte(previousVersion)
			})
			exc, phaseLog := realInspectExecutioner(t, mach)

			require.NoError(t, detectOSVersion(exc, mach))

			assert.Equal(t, tt.want, mach.MetaInspect.Load().OSVersion.String())
			assert.Equal(t, []string{"cat /etc/os-release"}, testutil.CommandLines(t, phaseLog))
		})
	}
}

// TestDetectOSVersion_BranchSelection pins the branch choice on the detected
// OS family: darwin probes sw_vers, linux (and unknown state) keeps the
// /etc/os-release path unchanged. Dry-run pins the command without executing.
func TestDetectOSVersion_BranchSelection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		os      string
		wantCmd string
	}{
		{"darwin host probes sw_vers", "Darwin", "sw_vers -productVersion"},
		{"linux host keeps the os-release path", "Linux", "cat /etc/os-release"},
		{"unknown OS family keeps the os-release path", "", "cat /etc/os-release"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			mach.MetaInspect.Update(func(mi *machine.MetaInspect) { mi.OS = stringbyte.StringByte(tt.os) })
			exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

			require.NoError(t, detectOSVersion(exc, mach))

			mi := mach.MetaInspect.Load()
			require.NotNil(t, mi)
			assert.Equal(t, tt.wantCmd, testutil.LastCommandLine(t, phaseLog))
			assert.Equal(t, "DRY_RUN", mi.OSVersion.String())
		})
	}
}

// nonEmptyCommandLines returns the recorded command lines, skipping the
// commandless ExecFn entries (mirrors the bootstrap package's helper).
func nonEmptyCommandLines(t *testing.T, phaseLog *phaselogs.PhaseLog) []string {
	t.Helper()

	var lines []string

	for _, line := range testutil.CommandLines(t, phaseLog) {
		if line != "" {
			lines = append(lines, line)
		}
	}

	return lines
}

// TestRunBootstrapModeInspect_DarwinHostGuard pins the macOS guard: a NixOS
// bootstrap preset fails closed on a detected darwin host before running any
// command, while linux hosts proceed and the nix-install mode stays allowed.
func TestRunBootstrapModeInspect_DarwinHostGuard(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		mode         installable.BootstrapMode
		os           string
		wantErr      string
		wantCommands []string
	}{
		{
			name:         "nixos bootstrap rejects a darwin host",
			mode:         installable.BootstrapNixOS,
			os:           "Darwin",
			wantErr:      "NixOS bootstrap requires a Linux target, but macOS was detected",
			wantCommands: nil,
		},
		{
			name:         "nixos bootstrap proceeds on a linux host",
			mode:         installable.BootstrapNixOS,
			os:           "Linux",
			wantCommands: []string{"cat /etc/os-release"},
		},
		{
			name:         "nix-install mode is allowed on a darwin host",
			mode:         installable.BootstrapNixInstall,
			os:           "Darwin",
			wantCommands: []string{"exec nix --version"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			mach.MetaInspect.Update(func(mi *machine.MetaInspect) { mi.OS = stringbyte.StringByte(tt.os) })

			leaf := &fleet.FleetLeaf{
				Installable: &installable.Installable{Preset: installable.Preset{Bootstrap: tt.mode}},
				Machine:     mach,
			}

			exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

			err := runBootstrapModeInspect(exc, leaf)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}

			lines := nonEmptyCommandLines(t, phaseLog)
			require.Len(t, lines, len(tt.wantCommands))

			for index, want := range tt.wantCommands {
				assert.Contains(t, lines[index], want)
			}
		})
	}
}
