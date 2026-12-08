package phaseops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // The subtests share the HOME set by this test.
func TestActivateGeneration_ResolvesLocalProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	require.NoError(t, os.Mkdir(filepath.Join(home, "profiles"), 0o700))

	closure := t.TempDir()
	activation := filepath.Join(closure, "activate")
	writePhaseTestCommand(t, activation, "")
	require.NoError(t, os.Symlink(closure, filepath.Join(home, "profiles", "home manager-2-link")))

	for _, tt := range []struct{ name, profile string }{
		{"home relative", "~/profiles/home manager"},
		// The missing directory does not matter to lexically normalized paths.
		{"absolute with dot segments and trailing slash", home + "/missing/../profiles/home manager/./"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mach := testutil.NewLocalMachine(t, false)
			exc, phaseLog := testutil.NewRealExecutioner(t, mach, phase.Rollback)
			preset := installable.Preset{ProfilePath: tt.profile, ActivationPath: "activate"}

			resolveErr, activationErr := ActivateGeneration(exc, mach, preset, "", 2, testutil.NewNixConfig())
			require.NoError(t, resolveErr)
			require.NoError(t, activationErr)
			assert.Equal(t, activation, testutil.LastCommandLine(t, phaseLog))
		})
	}
}

func TestSetProfile_UsesResolvedLocalPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	bin := t.TempDir()
	t.Setenv("PATH", bin)
	profileArgv := recordPhaseTestCommand(t, bin, "nix-env", "")

	mach, exc, _, nixCfg := realRootActivation(t)
	preset := installable.Preset{IsSystemLevel: new(true)}

	require.NoError(t, SetProfile(exc, mach, preset, "~/profiles/home manager", compositionClosure, "root", nixCfg))
	assert.Equal(t,
		[]string{"--profile", filepath.Join(home, "profiles", "home manager"), "--set", compositionClosure},
		readStubArgv(t, profileArgv),
	)
}

func TestFindGenerationClosure_LeavesTildeForTargetShell(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	const profile = "~/profiles/home-manager"

	local := testutil.NewLocalMachine(t, true)
	exc, phaseLog := testutil.NewDryRunExecutioner(t, local, phase.Rollback)

	_, err := FindGenerationClosure(exc, local, installable.Preset{}, "root", profile, 2)
	require.NoError(t, err)
	assert.Equal(t, `su -l root -c XDG_RUNTIME_DIR=/run/user/$(id -u) 'readlink' ~/profiles/home-manager-2-link`,
		testutil.LastCommandLine(t, phaseLog))

	remote := newRemoteMachine("192.0.2.1")
	exc, phaseLog = testutil.NewDryRunExecutioner(t, remote, phase.Rollback)

	_, err = FindGenerationClosure(exc, remote, installable.Preset{}, "", profile, 2)
	require.NoError(t, err)
	assert.Contains(t, testutil.LastCommandLine(t, phaseLog), "192.0.2.1 'readlink' ~/profiles/home-manager-2-link")
}
