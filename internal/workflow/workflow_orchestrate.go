package workflow

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/pkg/errors"
)

// buildBarrier shares the first arriving worker's Build result, including a
// failure, with every other worker of the same installable.
type buildBarrier struct {
	once sync.Once
	err  error
}

var errBuildPanic = errors.New("onceasync: fn panicked")

func (b *buildBarrier) run(build func() error) error {
	b.once.Do(func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				b.err = errors.Wrapf(errBuildPanic, "%v", recovered)
			}
		}()

		b.err = build()
	})

	return b.err
}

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
	var buildBarriers map[string]*buildBarrier
	if slices.Contains(w.conf.Phases, phase.Build) {
		buildBarriers = make(map[string]*buildBarrier)
	}

	for fleetLeaf := range w.conf.Fleet.AllMachines() {
		var barrier *buildBarrier

		if buildBarriers != nil {
			key := fleetLeaf.Installable.Xpath.String()
			barrier = buildBarriers[key]

			if barrier == nil {
				barrier = &buildBarrier{}
				buildBarriers[key] = barrier
			}
		}

		subPool.SubmitErr(func() error {
			return w.runMachinePhases(fleetLeaf, barrier, &failedCount)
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

func (w *Workflow) runMachinePhases(fleetLeaf *fleet.FleetLeaf, barrier *buildBarrier, failedCount *atomic.Int32) error {
	defer func() {
		fleetLeaf.Machine.Bootstrap.SSH.KnownHostsFile.RemoveIfTemporary()
	}()

	for _, phaseI := range w.conf.Phases {
		err := w.runPhaseForMachine(phaseI, fleetLeaf, barrier)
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

func (w *Workflow) runPhaseForMachine(phaseI phase.Phase, fleetLeaf *fleet.FleetLeaf, barrier *buildBarrier) error {
	if phaseI == phase.Build {
		inst := fleetLeaf.Installable
		err := barrier.run(func() error {
			return w.runPhaseWithRetry(phaseI, fleetLeaf, inst.Logs, inst.Xpath)
		})

		return errors.Wrap(err, "failed to run once-per-scope phase")
	}

	mach := fleetLeaf.Machine

	return w.runPhaseWithRetry(phaseI, fleetLeaf, mach.Logs, mach.Xpath)
}
