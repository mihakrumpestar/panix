package logs

import (
	"time"

	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
)

// Logs holds the log state embedded in Fleet, Flake, Configuration, Machine.
type Logs struct {
	PhaseLogs *phaselogs.PhaseLogs             `json:"phase_logs"`
	TAS       *atomictimeandstate.TimeAndState `json:"tas,omitempty"`
}

func New() *Logs {
	return &Logs{
		PhaseLogs: phaselogs.NewPhaseLogs(),
		TAS:       &atomictimeandstate.TimeAndState{},
	}
}

// Version returns the TAS state version counter. Increments on state transitions.
func (l *Logs) Version() uint64 {
	return l.TAS.StateVersion()
}

// SetDuration replaces the cached duration on TAS without bumping stateVersion.
func (l *Logs) SetDuration(d time.Duration) {
	l.TAS.SetDuration(d)
}

func (l *Logs) Clear() {
	l.PhaseLogs.Clear()
	l.TAS = &atomictimeandstate.TimeAndState{}
}

// PostUnmarshalInit restores containers and derived command paths in a recorded log scope.
// An absent scope stays nil.
func (l *Logs) PostUnmarshalInit() {
	if l == nil {
		return
	}

	if l.PhaseLogs == nil {
		l.PhaseLogs = phaselogs.NewPhaseLogs()
	}

	if l.TAS == nil {
		l.TAS = &atomictimeandstate.TimeAndState{}
	}

	l.PhaseLogs.ForEach(func(_ phase.Phase, phaseLog *phaselogs.PhaseLog) bool {
		if phaseLog == nil || phaseLog.CommandLogs == nil {
			return true
		}

		phaseLog.CommandLogs.ForEach(func(_ int, cmd *command.CommandLog) bool {
			if cmd != nil {
				cmd.PostUnmarshalInit()
			}

			return true
		})

		return true
	})
}

type ReachedPhase struct {
	Phase  phase.Phase
	Log    *phaselogs.PhaseLog
	Timing *atomictimeandstate.TimeAndState
}

// FoldPhaseLogs syncs the machine's timer and returns the last reached phase
// and its timing sample. Inputs are in lookup precedence, from local to shared.
func FoldPhaseLogs(target *atomictimeandstate.TimeAndState, phases []phase.Phase, inputs ...*phaselogs.PhaseLogs) ReachedPhase {
	var last ReachedPhase

	var timing atomictimeandstate.TimeAndState

	var intervals intervalAccumulator

	// Stop after the first errored or still-running phase.
	// Phases from higher scopes (e.g. configuration-level "build") may already be
	// finished by another machine's goroutine via OnceAsync, but if the previous
	// machine-level phase hasn't completed yet the machine hasn't actually reached
	// this phase.
	for _, phaseI := range phases {
		phaseLog := findPhaseLog(phaseI, inputs...)
		if phaseLog == nil {
			// A planned Inspect phase cannot be skipped per machine. If it
			// has not started, this machine cannot have reached shared Build.
			if phaseI == phase.Inspect {
				break
			}

			continue
		}

		tas := phaseLog.TimeAndState
		// Refresh the phase's cached elapsed duration for live display and capture.
		_, _ = tas.DurationOrElapsedTime()
		sample := tas.Load()
		last = ReachedPhase{Phase: phaseI, Log: phaseLog, Timing: sample}
		timing.EndError = sample.EndError

		if sample.HasStarted() {
			timing.StartTime = sample.StartTime
			intervals.add(sample.StartTime, sample.EndTime)
		}

		if sample.EndError != nil || !sample.IsFinished() {
			break
		}
	}

	timing.DurationCache = intervals.total()

	if timing.HasStarted() {
		timing.EndTime = last.Timing.EndTime
		if timing.EndError != nil && !timing.IsFinished() {
			timing.EndTime = timing.StartTime
		}
	}

	target.SyncFrom(&timing)

	return last
}

// findPhaseLog looks up a phase in the given PhaseLogs inputs, returning the
// first match. Returns nil if not found in any input.
func findPhaseLog(phase phase.Phase, inputs ...*phaselogs.PhaseLogs) *phaselogs.PhaseLog {
	for _, pl := range inputs {
		if pl == nil {
			continue
		}

		log, ok := pl.Get(phase)
		if ok {
			return log
		}
	}

	return nil
}

// intervalAccumulator merges overlapping time intervals on the fly, producing
// the union duration. Phases must be added in chronological order.
//
// Phases from different scopes can run concurrently (e.g. configuration-level
// "build" runs via OnceAsync while a machine-level "bootstrap" is still in
// progress on another goroutine). Simply summing each phase's duration would
// double-count the overlapping time window. The accumulator merges overlapping
// intervals, counting each moment exactly once. This also correctly excludes
// gaps between retry attempts, since a retried phase's StartTime is reset.
type intervalAccumulator struct {
	duration time.Duration
	curStart time.Time
	curEnd   time.Time
}

func (a *intervalAccumulator) add(start, end time.Time) {
	if end.IsZero() {
		end = time.Now()
	}

	switch {
	case a.curStart.IsZero():
		// First interval.
		a.curStart = start
		a.curEnd = end
	case start.Before(a.curEnd):
		// Overlapping; extend current interval.
		if end.After(a.curEnd) {
			a.curEnd = end
		}
	default:
		// Non-overlapping; finalize current interval and start a new one.
		a.duration += a.curEnd.Sub(a.curStart)
		a.curStart = start
		a.curEnd = end
	}
}

func (a *intervalAccumulator) total() time.Duration {
	if !a.curStart.IsZero() {
		a.duration += a.curEnd.Sub(a.curStart)
	}

	return a.duration
}
