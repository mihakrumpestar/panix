package fleet

import (
	"context"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/pkg/errors"
)

type MachineInfo struct {
	Xpath       xpath.Xpath
	MetaInspect machine.MetaInspect
	State       machine.State
	Duration    time.Duration
	LastCommand *command.CommandLog // Last command of the reached phase, live only.

	MachineName stringbyte.StringByte
	FlakeName   stringbyte.StringByte
	OutputType  stringbyte.StringByte
	OutputName  stringbyte.StringByte
}

// Recalculate folds live phase logs into machine progress, then rolls each
// level's timers up as its children are visited.
func (f *Fleet) Recalculate(phases []phase.Phase) {
	f.CacheMachineInfos = f.CacheMachineInfos[:0]

	var duration time.Duration

	for _, entry := range f.Flakes {
		flk := entry.Value
		f.recalculateFlake(flk, phases)
		duration = max(duration, flk.Logs.TAS.DurationCache)
	}

	f.Logs.SetDuration(duration)
}

func (f *Fleet) recalculateFlake(flk *flake.Flake, phases []phase.Phase) {
	var rollup progressRollup

	for _, entry := range flk.AllInstallables() {
		inst := entry.Value
		f.recalculateInstallable(flk, inst, phases)
		rollup.add(inst.Logs.TAS)
	}

	rollup.apply(flk.Logs.TAS)
}

func (f *Fleet) recalculateInstallable(flk *flake.Flake, inst *installable.Installable, phases []phase.Phase) {
	var rollup progressRollup

	for _, entry := range inst.Machines {
		mach := entry.Value
		last := logs.FoldPhaseLogs(mach.Logs.TAS, phases, mach.Logs.PhaseLogs, inst.Logs.PhaseLogs, flk.Logs.PhaseLogs)

		var cmd *command.CommandLog
		if last.Log != nil {
			cmd, _ = last.Log.CommandLogs.Last()
			updateMachineState(mach, last, phases[len(phases)-1], cmd)
		}

		rollup.add(mach.Logs.TAS)
		f.CacheMachineInfos = append(f.CacheMachineInfos, machineInfo(flk, inst, mach, cmd))
	}

	rollup.apply(inst.Logs.TAS)
}

type progressRollup struct {
	duration   time.Duration
	unfinished bool
}

func (r *progressRollup) add(child *atomictimeandstate.TimeAndState) {
	r.duration = max(r.duration, child.DurationCache)
	r.unfinished = r.unfinished || !child.IsFinished()
}

func (r *progressRollup) apply(target *atomictimeandstate.TimeAndState) {
	target.SetDuration(r.duration)

	switch {
	case r.unfinished && !target.HasStarted():
		target.SetStarted(time.Now())
	case r.unfinished:
		target.MarkRunning()
	default:
		target.MarkFinished()
	}
}

func updateMachineState(mach *machine.Machine, last logs.ReachedPhase, finalPhase phase.Phase, cmd *command.CommandLog) {
	// Commands only provide text. A commandless phase still advances state,
	// and updating the existing state preserves the workflow's ActiveSSH.
	var runningMsg, failedMsg stringbyte.StringByte
	if cmd != nil {
		runningMsg = stringbyte.StringByte(cmd.StatusIfRunning)
		failedMsg = stringbyte.StringByte(cmd.StatusIfFailed)
	}

	endErr := last.Timing.EndError

	mach.State.Update(func(state *machine.State) {
		state.Phase = last.Phase
		state.Error = nil

		switch {
		case !last.Timing.IsFinished() || (endErr != nil && errors.Is(errors.Cause(endErr.Err()), context.Canceled)):
			state.Status = stats.Running
			state.StatusMsg = runningMsg
		case endErr != nil:
			state.Status = stats.Failed
			state.StatusMsg = failedMsg
			state.Error = endErr
		default:
			state.Status = stats.Done
			state.StatusMsg = "done"

			if last.Phase != finalPhase {
				state.StatusMsg = stringbyte.StringByte(last.Phase.String() + " done")
			}
		}
	})
}

// RefreshMachineInfos projects recorded state into rows for replay and final
// render without touching the persisted timers, phase logs, or machine state.
func (f *Fleet) RefreshMachineInfos() {
	f.CacheMachineInfos = f.CacheMachineInfos[:0]

	for leaf := range f.AllMachines() {
		f.CacheMachineInfos = append(f.CacheMachineInfos, machineInfo(leaf.Flake, leaf.Installable, leaf.Machine, nil))
	}
}

func machineInfo(flk *flake.Flake, inst *installable.Installable, mach *machine.Machine, cmd *command.CommandLog) MachineInfo {
	row := MachineInfo{
		Xpath:       mach.Xpath,
		Duration:    mach.Logs.TAS.DurationCache,
		LastCommand: cmd,
		MachineName: mach.Name,
		FlakeName:   flk.Name,
		OutputType:  stringbyte.StringByte(inst.Type),
		OutputName:  stringbyte.StringByte(inst.Name),
	}

	if mach.MetaInspect != nil {
		if meta := mach.MetaInspect.Load(); meta != nil {
			row.MetaInspect = *meta
		}
	}

	if state := mach.State.Load(); state != nil {
		row.State = *state
	}

	return row
}
