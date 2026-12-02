package inspect

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/internal/workflow/phaseops"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	absentNixOutput = "panix:nix-not-on-path"
	healthyNixStub  = `#!/bin/sh
test "$#" = 1 && test "$1" = --version || exit 2
printf '%s\n' 'note: panix:nix-not-on-path is the probe marker' >&2
printf '%s\n' 'nix (Nix) 2.26.0'
`
	brokenNixStub = `#!/bin/sh
printf '%s\n' 'panix:nix-not-on-path' 'broken nix executable' >&2
exit 127
`
)

type nixProbeCase struct {
	name, nixScript, wantError, wantOutput string
	mode                                  installable.BootstrapMode
	disableInstall, wantAvailable          bool
	wantExit                              int
}

//nolint:paralleltest // t.Setenv isolates PATH for each real executioner probe.
func TestRunBootstrapModeInspect_NixProbe(t *testing.T) {
	tests := []nixProbeCase{
		{
			name:       "missing nix is tolerated",
			mode:       installable.BootstrapNixInstall,
			wantOutput: absentNixOutput,
		},
		{
			name:           "missing nix when installation is disabled",
			mode:           installable.BootstrapNixInstall,
			disableInstall: true,
			wantError:      `"bootstrap.disable_nix_install" prevents installing it`,
			wantOutput:     absentNixOutput,
		},
		{
			name:       "regular outputs require nix",
			mode:       installable.BootstrapNone,
			wantError:  "nix not found on target PATH",
			wantOutput: absentNixOutput,
		},
		{
			name:          "healthy nix runs its version command",
			mode:          installable.BootstrapNixInstall,
			nixScript:     healthyNixStub,
			wantOutput:    "nix (Nix) 2.26.0",
			wantAvailable: true,
		},
		{
			name:       "broken nix is not missing even if it prints the marker",
			mode:       installable.BootstrapNixInstall,
			nixScript:  brokenNixStub,
			wantError:  "exit status 127",
			wantOutput: "broken nix executable",
			wantExit:   127,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertNixProbe(t, tt)
		})
	}
}

func assertNixProbe(t *testing.T, tt nixProbeCase) {
	t.Helper()

	isolateNixProbePath(t, tt.nixScript)

	mach := newSkipTestMachine(t, false, "")
	mach.Bootstrap.DisableNixInstall = tt.disableInstall
	mach.MetaInspect.Update(func(mi *machine.MetaInspect) { mi.NixAvailable = !tt.wantAvailable })

	leaf := &fleet.FleetLeaf{
		Installable: &installable.Installable{Preset: installable.Preset{Bootstrap: tt.mode}},
		Machine:     mach,
	}
	exc, phaseLog := realInspectExecutioner(t, mach)

	err := runBootstrapModeInspect(exc, leaf)
	if tt.wantError == "" {
		require.NoError(t, err)
	} else {
		require.ErrorContains(t, err, tt.wantError)
	}

	if tt.wantError != "" && tt.wantOutput == absentNixOutput {
		require.ErrorIs(t, err, phaseops.ErrNixMissing)
	} else {
		require.NotErrorIs(t, err, phaseops.ErrNixMissing)
	}

	if tt.wantExit != 0 {
		var exitErr *exec.ExitError

		require.ErrorAs(t, err, &exitErr)
		assert.Equal(t, tt.wantExit, exitErr.ExitCode())
	}

	assert.Equal(t, tt.wantAvailable, mach.MetaInspect.Load().NixAvailable)
	require.Len(t, testutil.CommandLines(t, phaseLog), 1)

	entry, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, "nix check", entry.Description)
	assert.Contains(t, entry.Output.String(), "transport diagnostic")
	assert.Contains(t, entry.Output.String(), tt.wantOutput)

	status := entry.TimeAndState.Load()
	assert.True(t, status.IsFinished())
	assert.Equal(t, tt.wantExit != 0, status.EndError != nil, "command failure state")
}

func isolateNixProbePath(t *testing.T, nixScript string) {
	t.Helper()

	// Simulate extra stderr mixed into the same PTY output as the marker.
	shellStub := "#!/bin/sh\nprintf '%s\\n' 'transport diagnostic' >&2\nexec /bin/sh \"$@\"\n"
	binDir := t.TempDir()

	//nolint:gosec // the test shell must be executable
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "sh"), []byte(shellStub), 0o700))

	if nixScript != "" {
		//nolint:gosec // the test Nix stub must be executable
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "nix"), []byte(nixScript), 0o700))
	}

	t.Setenv("PATH", binDir)
}

func TestRunBootstrapModeInspect_NixProbeStartupFailure(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // Neither sh nor nix may be launched.

	mach := newSkipTestMachine(t, false, "")
	mach.MetaInspect.Update(func(mi *machine.MetaInspect) { mi.NixAvailable = true })
	exc, _ := realInspectExecutioner(t, mach)

	err := checkNixForInstall(exc, mach)
	require.ErrorContains(t, err, "failed to start pty")
	assert.False(t, mach.MetaInspect.Load().NixAvailable)
}
