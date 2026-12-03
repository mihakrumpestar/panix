package workflow

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/onceasync"
	"github.com/pkg/errors"
)

// StartWorkflow orchestrates the execution of all phases.
func (w *Workflow) StartWorkflow() error {
	defer func() {
		w.updateHook.Close()
		close(w.done)
	}()

	subPool := w.state.Pool.NewGroup()

	w.groupCtx = subPool.Context()

	var failedCount atomic.Int32

	// Only the submitter touches the map. Each worker gets its own pointer to
	// the shared result before it runs, but Build starts at the first worker to reach it.
	var buildBarriers map[string]*onceasync.OnceAsync
	if slices.Contains(w.conf.Phases, phase.Build) {
		buildBarriers = make(map[string]*onceasync.OnceAsync)
	}

	for fleetLeaf := range w.conf.Fleet.AllMachines() {
		var buildBarrier *onceasync.OnceAsync

		if buildBarriers != nil {
			key := fleetLeaf.Installable.Xpath.String()
			buildBarrier = buildBarriers[key]

			if buildBarrier == nil {
				buildBarrier = onceasync.NewOnceAsync()
				buildBarriers[key] = buildBarrier
			}
		}

		subPool.SubmitErr(func() error {
			return w.runMachinePhases(fleetLeaf, buildBarrier, &failedCount)
		})
	}

	err := subPool.Wait()

	if err != nil && !errors.Is(err, context.Canceled) {
		return errors.Wrap(err, "workflow execution failed")
	}

	if w.ctx.Err() == nil {
		n := failedCount.Load()
		if n > 0 {
			return errors.Errorf("workflow completed with %d machine(s) failed", n)
		}
	}

	return nil
}

func (w *Workflow) runMachinePhases(fleetLeaf *fleet.FleetLeaf, buildBarrier *onceasync.OnceAsync, failedCount *atomic.Int32) error {
	defer func() {
		fleetLeaf.Machine.Bootstrap.SSH.KnownHostsFile.RemoveIfTemporary()
	}()

	for _, phaseI := range w.conf.Phases {
		err := w.runPhaseForMachine(phaseI, fleetLeaf, buildBarrier)
		if err == nil {
			continue
		}

		if w.conf.Flags.RequireAllSuccess {
			return err
		}

		failedCount.Add(1)

		break
	}

	return nil
}

func (w *Workflow) runPhaseForMachine(phaseI phase.Phase, fleetLeaf *fleet.FleetLeaf, buildBarrier *onceasync.OnceAsync) error {
	if phaseI == phase.Build {
		inst := fleetLeaf.Installable
		err := buildBarrier.Do(func() error {
			return w.runPhaseWithRetry(phaseI, fleetLeaf, inst.Logs, inst.Xpath)
		})

		return errors.Wrap(err, "failed to run once-per-scope phase")
	}

	mach := fleetLeaf.Machine

	return w.runPhaseWithRetry(phaseI, fleetLeaf, mach.Logs, mach.Xpath)
}
