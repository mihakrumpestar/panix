package fleet

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var progressTestPhases = []phase.Phase{phase.Inspect, phase.Build, phase.Activate}

var errProgressProbe = errors.New("probe error")

func TestRecalculateProgressOverlapAndRollup(t *testing.T) {
	t.Parallel()

	fleetI, flakeI, inst := newProgressTestFleet("zulu", "alpha")
	first, _ := inst.Machines.Get("zulu")
	second, _ := inst.Machines.Get("alpha")
	start := time.Unix(100, 0)

	finishProgressPhase(first.Logs.PhaseLogs, phase.Inspect, start, 0, 4*time.Second)
	finishProgressPhase(second.Logs.PhaseLogs, phase.Inspect, start, time.Second, 3*time.Second)
	finishProgressPhase(inst.Logs.PhaseLogs, phase.Build, start, 2*time.Second, 6*time.Second)
	finishProgressPhase(first.Logs.PhaseLogs, phase.Activate, start, 8*time.Second, 10*time.Second)

	fleetI.Recalculate(progressTestPhases)

	rows := fleetI.CacheMachineInfos
	require.Len(t, rows, 2)
	assert.Equal(t, "zulu", rows[0].MachineName.String())
	assert.Equal(t, phase.Activate, rows[0].State.Phase)
	assert.Equal(t, stats.Done, rows[0].State.Status)
	assert.Equal(t, "done", rows[0].State.StatusMsg.String())
	assert.Equal(t, "alpha", rows[1].MachineName.String())
	assert.Equal(t, phase.Build, rows[1].State.Phase)
	assert.Equal(t, stats.Done, rows[1].State.Status)
	assert.Equal(t, "build done", rows[1].State.StatusMsg.String())

	// First machine: [0s, 6s] ∪ [8s, 10s]. Second machine: [1s, 6s].
	const longest = 8 * time.Second

	assert.Equal(t, longest, first.Logs.TAS.DurationCache)
	assert.Equal(t, 5*time.Second, second.Logs.TAS.DurationCache)
	assert.Equal(t, longest, fleetI.Logs.TAS.DurationCache)

	for _, timing := range []*atomictimeandstate.TimeAndState{inst.Logs.TAS, flakeI.Logs.TAS} {
		assert.Equal(t, longest, timing.DurationCache)
		assert.True(t, timing.IsFinished())
	}
}

func TestRecalculateProgressStopsBeforeSharedBuild(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		fleetI, flakeI, inst := newProgressTestFleet("active", "pending")
		active, _ := inst.Machines.Get("active")
		active.State.Update(func(state *machine.State) { state.ActiveSSH = machine.SSHTypeKexec })

		inspect := active.Logs.PhaseLogs.GetOrCreate(phase.Inspect)
		inspect.TimeAndState.StartTimer()
		inspect.NewCommand(active.Xpath, "probe", "probing", "probe failed", nil, 0)

		build := inst.Logs.PhaseLogs.GetOrCreate(phase.Build)
		build.TimeAndState.StartTimer()

		time.Sleep(time.Second)
		fleetI.Recalculate(progressTestPhases)
		assertInspectState(t, active, stats.Running, "probing", nil)
		assert.Equal(t, time.Second, inspect.TimeAndState.Load().DurationCache)
		assert.Equal(t, time.Second, active.Logs.TAS.DurationCache)
		assert.Equal(t, uint64(1), active.Logs.Version())

		inspect.TimeAndState.EndTimerWithError(errProgressProbe)
		fleetI.Recalculate(progressTestPhases)
		assertInspectState(t, active, stats.Failed, "probe failed", errProgressProbe)
		require.ErrorIs(t, active.Logs.TAS.EndError.Err(), errProgressProbe)
		assert.True(t, active.Logs.TAS.IsFinished())
		assert.Equal(t, uint64(2), active.Logs.Version())

		inspect.Clear()
		inspect.TimeAndState.StartTimer()
		fleetI.Recalculate(progressTestPhases)
		assertInspectState(t, active, stats.Running, "", nil)
		assert.Nil(t, active.Logs.TAS.EndError)
		assert.False(t, active.Logs.TAS.IsFinished())
		assert.Zero(t, active.Logs.TAS.DurationCache)
		assert.Equal(t, uint64(3), active.Logs.Version())

		time.Sleep(time.Second)
		inspect.TimeAndState.EndTimerWithError(errors.Wrap(context.Canceled, "probe canceled"))
		fleetI.Recalculate(progressTestPhases)
		assertInspectState(t, active, stats.Running, "", nil)
		require.ErrorIs(t, active.Logs.TAS.EndError.Err(), context.Canceled)
		assert.True(t, active.Logs.TAS.IsFinished())
		assert.Equal(t, uint64(4), active.Logs.Version())
		assert.Equal(t, time.Second, active.Logs.TAS.DurationCache)

		require.Len(t, fleetI.CacheMachineInfos, 2)
		assert.Empty(t, fleetI.CacheMachineInfos[1].State.Phase, "pending machine has not reached shared Build")
		assert.Empty(t, fleetI.CacheMachineInfos[1].State.Status)
		assert.Zero(t, build.TimeAndState.Load().DurationCache, "unreached phases are not sampled")
		assert.False(t, inst.Logs.TAS.IsFinished(), "an unstarted child still keeps its parent live")
		assert.False(t, flakeI.Logs.TAS.IsFinished())
	})
}

func newProgressTestFleet(machineNames ...string) (*Fleet, *flake.Flake, *installable.Installable) {
	fleetI := &Fleet{}
	fleetI.Init()

	flakeI := &flake.Flake{}
	flakeI.Init("flake0", &fleetI.Attributes)
	fleetI.Flakes = atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *flake.Flake]{Key: "flake0", Value: flakeI},
	)

	inst := &installable.Installable{}
	inst.Init("nixosConfigurations", "cfg0", &flakeI.Attributes, nil)
	outputs := atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installable.Installable]{Key: "cfg0", Value: inst},
	)
	flakeI.Installables = atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installable.Outputs]{Key: "nixosConfigurations", Value: outputs},
	)

	if len(machineNames) > 0 {
		inst.Machines = atomicorderedmap.NewDict[*machine.Machine]()
	}

	for _, name := range machineNames {
		mach := &machine.Machine{}
		mach.Init(name, &inst.Attributes)
		inst.Machines.Set(name, mach)
	}

	return fleetI, flakeI, inst
}

func finishProgressPhase(phaseLogs *phaselogs.PhaseLogs, phaseI phase.Phase, start time.Time, from, to time.Duration) {
	timing := phaseLogs.GetOrCreate(phaseI).TimeAndState
	timing.Update(func(state *atomictimeandstate.TimeAndState) {
		state.SetStarted(start.Add(from))
		state.SetFinished(start.Add(to), nil)
	})
}

func assertInspectState(t *testing.T, mach *machine.Machine, status stats.StatsState, message string, phaseErr error) {
	t.Helper()

	state := mach.State.Load()
	assert.Equal(t, phase.Inspect, state.Phase)
	assert.Equal(t, status, state.Status)
	assert.Equal(t, message, state.StatusMsg.String())
	assert.Equal(t, machine.SSHTypeKexec, state.ActiveSSH)
	require.ErrorIs(t, state.Error.Err(), phaseErr)
}
