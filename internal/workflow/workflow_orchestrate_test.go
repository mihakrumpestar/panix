package workflow

import (
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/workflow/phasehandler"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartWorkflowBuildOncePerInstallable(t *testing.T) {
	t.Parallel()

	const machinesPerInstallable = 4

	conf := makeWorkflowTestConfig(machinesPerInstallable, 2)
	conf.Flags.ExitOnComplete = true
	first := firstWorkflowTestLeaf(t, conf)
	failedMachine := first.Machine
	workflowInst, err := NewWorkflow(t.Context(), conf)
	require.NoError(t, err)

	var activated atomic.Int32

	workflowInst.handlers[phase.Inspect] = phasehandler.HandlerFunc(func(exc *executioner.Executioner, leaf *fleet.FleetLeaf) error {
		if leaf.Machine == failedMachine {
			return os.ErrPermission
		}

		return logTestPhase(exc)
	})
	workflowInst.handlers[phase.Build] = phasehandler.HandlerFunc(func(exc *executioner.Executioner, leaf *fleet.FleetLeaf) error {
		assertCompletedPhase(t, leaf.Machine.Logs, phase.Inspect)

		return logTestPhase(exc)
	})
	workflowInst.handlers[phase.Activate] = phasehandler.HandlerFunc(func(_ *executioner.Executioner, leaf *fleet.FleetLeaf) error {
		assertCompletedPhase(t, leaf.Installable.Logs, phase.Build)
		activated.Add(1)

		return nil
	})

	require.EqualError(t, workflowInst.StartWorkflow(), "workflow completed with 1 machine(s) failed")
	assert.Equal(t, int32(2*machinesPerInstallable-1), activated.Load())

	for leaf := range conf.Fleet.AllMachines() {
		if leaf.Machine != failedMachine {
			assertPhaseCommand(t, leaf.Machine.Logs, phase.Inspect, leaf.Machine.PhaseXpaths[phase.Inspect])
		}

		_, hasBuildLog := leaf.Machine.Logs.PhaseLogs.Get(phase.Build)
		assert.False(t, hasBuildLog, "Build must log on the installable")
	}

	for _, entry := range first.Flake.AllInstallables() {
		inst := entry.Value
		assertPhaseCommand(t, inst.Logs, phase.Build, inst.PhaseXpaths[phase.Build])
	}
}

func TestStartWorkflowBuildFailureStopsWaiters(t *testing.T) {
	t.Parallel()

	const machineCount = 8

	conf := makeWorkflowTestConfig(machineCount/2, 2)
	conf.Flags.ExitOnComplete = true

	var outputs []*installable.Installable
	for _, entry := range firstWorkflowTestLeaf(t, conf).Flake.AllInstallables() {
		outputs = append(outputs, entry.Value)
	}

	require.Len(t, outputs, 2)

	// Match the old registry's XPath key, even for separate installable objects.
	outputs[0].Xpath = xpath.New("lab", "nixosConfigurations", "part/name")
	outputs[1].Xpath = xpath.New("lab", "nixosConfigurations", "part", "name")
	workflowInst, err := NewWorkflow(t.Context(), conf)
	require.NoError(t, err)

	inspected := make(chan struct{}, machineCount)

	var builds atomic.Int32

	workflowInst.handlers[phase.Inspect] = phasehandler.HandlerFunc(func(*executioner.Executioner, *fleet.FleetLeaf) error {
		inspected <- struct{}{}

		return nil
	})
	workflowInst.handlers[phase.Build] = phasehandler.HandlerFunc(func(*executioner.Executioner, *fleet.FleetLeaf) error {
		if builds.Add(1) > 1 {
			return os.ErrPermission
		}

		timeout := time.After(time.Second)

		for range machineCount {
			select {
			case <-inspected:
			case <-timeout:
				t.Error("not all machines inspected while Build was running")

				return os.ErrDeadlineExceeded
			}
		}

		return os.ErrPermission
	})
	workflowInst.handlers[phase.Activate] = phasehandler.HandlerFunc(func(*executioner.Executioner, *fleet.FleetLeaf) error {
		t.Error("activation must not run after Build fails")

		return nil
	})

	require.EqualError(t, workflowInst.StartWorkflow(), "workflow completed with 8 machine(s) failed")
	assert.Equal(t, int32(1), builds.Load())
}

func TestStartWorkflowBuildRunsOnFirstArrival(t *testing.T) {
	t.Parallel()

	conf := makeWorkflowTestConfig(2, 1)
	conf.Flags.ExitOnComplete = true
	conf.Phases = []phase.Phase{phase.Inspect, phase.Build}
	first := firstWorkflowTestLeaf(t, conf).Machine
	workflowInst, err := NewWorkflow(t.Context(), conf)
	require.NoError(t, err)

	started := make(chan struct{})
	builds := make(chan bool, 2)

	var start sync.Once

	workflowInst.handlers[phase.Inspect] = phasehandler.HandlerFunc(func(_ *executioner.Executioner, leaf *fleet.FleetLeaf) error {
		if leaf.Machine != first {
			return nil
		}

		select {
		case <-started:
			return nil
		case <-time.After(time.Second):
			return os.ErrDeadlineExceeded
		}
	})
	workflowInst.handlers[phase.Build] = phasehandler.HandlerFunc(func(_ *executioner.Executioner, leaf *fleet.FleetLeaf) error {
		builds <- leaf.Machine == first

		start.Do(func() { close(started) })

		return nil
	})

	require.NoError(t, workflowInst.StartWorkflow())
	require.Len(t, builds, 1)
	assert.False(t, <-builds, "the first submitted machine was still in Inspect")
}

func TestStartWorkflowRequiredBuildError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		handler     phasehandler.HandlerFunc
		wantCause   error
		wantMessage string
	}{
		{
			"error", func(*executioner.Executioner, *fleet.FleetLeaf) error { return os.ErrPermission },
			os.ErrPermission, "phase execution failed: permission denied",
		},
		{
			"panic", func(*executioner.Executioner, *fleet.FleetLeaf) error { panic("injected Build panic") },
			nil, "injected Build panic: onceasync: fn panicked",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			conf := makeWorkflowTestConfig(1, 1)
			conf.Flags.RequireAllSuccess = true
			conf.Phases = []phase.Phase{phase.Build}
			workflowInst, err := NewWorkflow(t.Context(), conf)
			require.NoError(t, err)

			workflowInst.handlers[phase.Build] = tt.handler

			err = workflowInst.StartWorkflow()
			require.EqualError(t, err, "workflow execution failed: failed to run once-per-scope phase: "+tt.wantMessage)

			if tt.wantCause != nil {
				require.ErrorIs(t, err, tt.wantCause)
			}
		})
	}
}

func TestBuildBarrierSharesPanic(t *testing.T) {
	t.Parallel()

	const workers = 4

	results := make(chan error, workers)

	var (
		barrier buildBarrier
		calls   atomic.Int32
	)

	for range workers {
		go func() {
			results <- barrier.run(func() error {
				calls.Add(1)

				panic("injected Build panic")
			})
		}()
	}

	deadline := time.After(time.Second)

	var first error

	for range workers {
		select {
		case result := <-results:
			require.ErrorIs(t, result, errBuildPanic)

			if first == nil {
				first = result
			}

			assert.Same(t, first, result)
		case <-deadline:
			t.Fatal("Build panic left a waiter blocked")
		}
	}

	assert.Equal(t, int32(1), calls.Load())
}

const testPhaseCommand = "recorded phase"

func logTestPhase(exc *executioner.Executioner) error {
	err := exc.ExecFn(testPhaseCommand, "running", "failed", func(*command.CommandLog) error { return nil })

	return errors.Wrap(err, "record test phase")
}

func assertCompletedPhase(t *testing.T, entityLogs *logs.Logs, phaseI phase.Phase) {
	t.Helper()

	phaseLog, ok := entityLogs.PhaseLogs.Get(phaseI)
	if assert.True(t, ok, "%s must have logged", phaseI) {
		state := phaseLog.TimeAndState.Load()
		assert.True(t, state.IsFinished(), "%s must have finished", phaseI)
		assert.Nil(t, state.EndError)
	}
}

func assertPhaseCommand(t *testing.T, entityLogs *logs.Logs, phaseI phase.Phase, phaseXpath xpath.Xpath) {
	t.Helper()

	phaseLog, ok := entityLogs.PhaseLogs.Get(phaseI)
	require.True(t, ok)
	require.Equal(t, 1, phaseLog.CommandLogs.Length())

	cmd, ok := phaseLog.CommandLogs.Get(0)
	require.True(t, ok)
	assert.Equal(t, phaseXpath.NewXpathWithAppend("0", testPhaseCommand), cmd.Xpath)
}
