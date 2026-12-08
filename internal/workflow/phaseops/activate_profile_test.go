package phaseops

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActivate_ProfileOverrideSkipsProbe(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)

	probeArgv := recordPhaseTestCommand(t, bin, "nix", "exit 1\n")
	overrideArgv := recordPhaseTestCommand(t, bin, "my-installer", "")

	mach, exc, _, nixCfg := realRootActivation(t)
	nixCfg.ProfileAddCommand = []string{"my-installer", "custom verb"}
	nixCfg.ProfileAddDefaultFlags = []string{}

	require.NoError(t, Activate(exc, mach, installable.Preset{}, compositionClosure, "", "", nixCfg))

	assert.NoFileExists(t, probeArgv)
	assert.Equal(t, []string{"custom verb", "--extra-experimental-features", "nix-command flakes"}, readStubArgv(t, overrideArgv))
}

//nolint:paralleltest // Each subtest replaces the process-wide PATH.
func TestActivate_ProfileProbeFailureStopsBeforeMutation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		body    string
		wantErr string
	}{
		{"unrecognized version", "printf '%s\\n' 'warning: not a real version line 2.36.0'\n", "unrecognized output from nix --version"},
		{"unsuccessful version command", "printf '%s\\n' 'nix (Nix) 2.36.0'\nexit 23\n", "exit status 23"},
		{"missing executable", "", "failed to start pty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)

			var probeArgv string
			if tt.body != "" {
				probeArgv = recordPhaseTestCommand(t, bin, "nix", tt.body)
			}

			profileArgv := recordPhaseTestCommand(t, bin, "nix-env", "")
			mach, exc, phaseLog, nixCfg := realRootActivation(t)

			err := Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg)

			require.ErrorIs(t, err, ErrPackageActivationPreflight)
			require.ErrorContains(t, err, tt.wantErr)
			require.ErrorContains(t, err, "nix.profile_add_command")
			assert.Equal(t, []string{"nix --version"}, testutil.CommandLines(t, phaseLog))
			assert.NoFileExists(t, profileArgv)

			if probeArgv != "" {
				assert.Equal(t, []string{"--version"}, readStubArgv(t, probeArgv))
			}
		})
	}
}

//nolint:paralleltest // Each subtest replaces the process-wide PATH.
func TestActivate_ProfileExecutionFailureIsNotPreflight(t *testing.T) {
	for _, tt := range []struct {
		name        string
		profileBody string
		nixBody     string
		wantErr     string
		wantNixArgv []string
		wantSteps   int
	}{
		{
			name:        "profile setting failed",
			profileBody: "exit 17\n",
			wantErr:     "failed to set profile",
			wantNixArgv: []string{"--version"},
			wantSteps:   2,
		},
		{
			name:        "install failed without retry",
			nixBody:     "if [ \"$1\" = profile ]; then exit 19; fi\n",
			wantErr:     "package installation failed",
			wantNixArgv: []string{"profile", "add", "--extra-experimental-features", "nix-command flakes", compositionClosure},
			wantSteps:   3,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)

			nixArgv := recordPhaseTestCommand(t, bin, "nix", profileVersionTestScript("nix (Nix) 2.36.0")+tt.nixBody)
			profileArgv := recordPhaseTestCommand(t, bin, "nix-env", tt.profileBody)

			mach, exc, phaseLog, nixCfg := realRootActivation(t)
			err := Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg)

			require.ErrorContains(t, err, tt.wantErr)
			require.NotErrorIs(t, err, ErrPackageActivationPreflight)
			assert.FileExists(t, profileArgv)
			assert.Equal(t, tt.wantNixArgv, readStubArgv(t, nixArgv))
			assert.Len(t, testutil.CommandLines(t, phaseLog), tt.wantSteps)
		})
	}
}

func TestActivate_ProfileDryRunDoesNotProbeOrInstall(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)

	nixArgv := recordPhaseTestCommand(t, bin, "nix", "exit 1\n")
	profileArgv := recordPhaseTestCommand(t, bin, "nix-env", "exit 1\n")

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	require.NoError(t, Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg))

	assert.NoFileExists(t, nixArgv)
	assert.NoFileExists(t, profileArgv)
	assert.Equal(t, []string{
		"nix --version",
		"nix-env --profile /nix/var/nix/profiles/system --set " + compositionClosure,
		"nix profile <add-or-install> --extra-experimental-features nix-command flakes " + compositionClosure,
	}, testutil.CommandLines(t, phaseLog))

	activation, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, "installing package", activation.StatusIfRunning)
}
