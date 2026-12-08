package phaseops

import (
	"os/user"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func realExecutionerFor(t *testing.T, mach *machine.Machine) (*executioner.Executioner, *phaselogs.PhaseLog) {
	t.Helper()

	return testutil.NewRealExecutioner(t, mach, phase.Inspect)
}

// TestRefreshSuperuser_LocalProbe runs the real probe through the local
// transport and pins that IsRoot matches the actual runtime identity; the stored
// value starts wrong, so the assertion proves the probe updated it.
func TestRefreshSuperuser_LocalProbe(t *testing.T) {
	t.Parallel()

	mach := newLocalTransferMachine(t, false)
	// Force a stale wrong value: the probe must overwrite it with reality.
	mach.MetaInspect.Store(&machine.MetaInspect{IsRoot: !isRunningRoot(t)})

	exc, phaseLog := realExecutionerFor(t, mach)

	require.NoError(t, RefreshSuperuser(exc, mach))

	mi := mach.MetaInspect.Load()
	require.NotNil(t, mi)
	assert.Equal(t, isRunningRoot(t), mi.IsRoot,
		"IsRoot must reflect the real running user")
	assert.True(t, mi.IsRootProbed, "a real probe must set IsRootProbed")

	assert.NotEmpty(t, testutil.CommandLines(t, phaseLog))
}

// A dry run uses a root placeholder only when Inspect has no real answer.
func TestRefreshSuperuser_DryRun(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		deployPhase phase.Phase
		probed      bool
		root        bool
	}{
		{"keep inspected non-root value", phase.Activate, true, false},
		{"fresh dry run defaults to root", phase.Inspect, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newLocalTransferMachine(t, false)
			mach.MetaInspect.Store(&machine.MetaInspect{IsRootProbed: tt.probed})
			exc, _ := testutil.NewDryRunExecutioner(t, mach, tt.deployPhase)
			require.NoError(t, RefreshSuperuser(exc, mach))

			mi := mach.MetaInspect.Load()
			require.NotNil(t, mi)
			assert.Equal(t, tt.root, mi.IsRoot)
			assert.Equal(t, tt.probed, mi.IsRootProbed)
		})
	}
}

func isRunningRoot(t *testing.T) bool {
	t.Helper()

	current, err := user.Current()
	require.NoError(t, err)

	return current.Uid == "0"
}
