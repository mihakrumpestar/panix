package workflow

import (
	"context"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartWorkflow_CancelledContextNoFailedCount(t *testing.T) {
	t.Parallel()

	conf := makeWorkflowTestConfig(1, 1)
	conf.Flags.DryRun = true

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	workflowInst, err := NewWorkflow(ctx, conf)
	require.NoError(t, err)

	err = workflowInst.StartWorkflow()
	if err != nil {
		assert.NotContains(t, err.Error(), "machine(s) failed",
			"cancelled workflow should not report failed machines")
	}
}

func TestStartWorkflow_CancelledDuringRun(t *testing.T) {
	t.Parallel()

	conf := makeWorkflowTestConfig(1, 1)
	conf.Flags.DryRun = true

	ctx, cancel := context.WithCancel(context.Background())

	workflowInst, err := NewWorkflow(ctx, conf)
	require.NoError(t, err)

	// Cancel after creating the workflow to simulate a restart scenario
	cancel()

	err = workflowInst.StartWorkflow()
	if err != nil {
		assert.NotContains(t, err.Error(), "machine(s) failed",
			"cancelled workflow should not report failed machine count")
	}
}

func TestCancelAsync_DoesNotBlock(t *testing.T) {
	t.Parallel()

	conf := makeWorkflowTestConfig(1, 1)
	conf.Flags.DryRun = true

	workflowInst, err := NewWorkflow(context.Background(), conf)
	require.NoError(t, err)

	// CancelAsync on a not-yet-started workflow must return immediately,
	// unlike Cancel() which would block forever on <-w.done.
	done := make(chan struct{})

	go func() {
		workflowInst.CancelAsync()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("CancelAsync blocked")
	}
}

func TestDone_ClosedAfterStartWorkflowReturns(t *testing.T) {
	t.Parallel()

	conf := makeWorkflowTestConfig(1, 1)
	conf.Flags.DryRun = true

	workflowInst, err := NewWorkflow(context.Background(), conf)
	require.NoError(t, err)

	select {
	case <-workflowInst.Done():
		t.Fatal("Done closed before StartWorkflow returned")
	default:
	}

	go func() { _ = workflowInst.StartWorkflow() }()

	select {
	case <-workflowInst.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed after StartWorkflow returned")
	}
}

func makeWorkflowTestConfig(machinesPerInstallable, installables int) *config.Config {
	fake := testutil.NewFaker()
	outputs := make([]*installable.Installable, installables)

	for idx := range outputs {
		machines := make([]*machine.Machine, machinesPerInstallable)
		for i := range machines {
			machines[i] = testutil.NewMachine()
		}

		outputs[idx] = fake.Installable(machines...)
	}

	flakeObj := fake.Flake(outputs...)
	flakeObj.Init("flake0", nil)

	for outputType, entry := range flakeObj.AllInstallables() {
		inst := entry.Value
		inst.Init(installable.FlakeOutputType(outputType), entry.Key, &flakeObj.Attributes, nil)

		for name, mach := range inst.Machines.All {
			mach.Init(name, &inst.Attributes)
			mach.State.Store(&machine.State{})
		}
	}

	return &config.Config{
		Fleet:  fake.Fleet(flakeObj),
		Phases: []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
	}
}

func firstWorkflowTestLeaf(t *testing.T, conf *config.Config) *fleet.FleetLeaf {
	t.Helper()

	var first *fleet.FleetLeaf
	for first = range conf.Fleet.AllMachines() {
		break
	}

	require.NotNil(t, first)

	return first
}
