package fleet

import (
	"iter"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type Fleet struct {
	attributes.Attributes

	Flakes tree.Entries[*flake.Flake] `json:"flakes"`

	// Internal
	Logs *logs.Logs `json:"logs,omitempty"`

	// Machine rows in topology order, reused by the progress/render caller.
	CacheMachineInfos []MachineInfo `json:"-"`
}

func (f *Fleet) Init() {
	f.Attributes.Init("", nil)
	f.Logs = logs.New()
}

// PostUnmarshalInit recomputes derived state that is not serialized (json:"-").
// Must be called after JSON deserialization (e.g. snapshot loading).
func (f *Fleet) PostUnmarshalInit() {
	for _, entry := range f.Flakes {
		flakeV := entry.Value
		if flakeV == nil {
			continue
		}

		flakeV.RebuildPhaseXpaths()

		if flakeV.Logs != nil {
			flakeV.Logs.PostUnmarshalInit()
		}

		for _, installableEntry := range flakeV.AllInstallables() {
			cfg := installableEntry.Value
			if cfg == nil {
				continue
			}

			cfg.RebuildPhaseXpaths()

			if cfg.Logs != nil {
				cfg.Logs.PostUnmarshalInit()
			}

			for _, mach := range cfg.Machines {
				postUnmarshalMachine(mach.Value)
			}
		}
	}
}

func postUnmarshalMachine(mach *machine.Machine) {
	if mach == nil {
		return
	}

	mach.PostUnmarshalInit()

	if mach.Logs == nil {
		return
	}

	mach.Logs.PhaseLogs.ForEach(func(_ phase.Phase, phaseLog *phaselogs.PhaseLog) bool {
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

func (f *Fleet) ResetState() {
	f.Logs.Clear()
	f.CacheMachineInfos = nil

	for _, flakeEntry := range f.Flakes {
		flakeV := flakeEntry.Value
		flakeV.Logs.Clear()

		for _, installableEntry := range flakeV.AllInstallables() {
			inst := installableEntry.Value
			inst.Logs.Clear()

			for _, mach := range inst.Machines {
				mach.Value.Logs.Clear()
				mach.Value.MetaInspect.Clear()
			}
		}
	}
}

// Helpers

type FleetLeaf struct {
	Flake       *flake.Flake
	Installable *installable.Installable
	Machine     *machine.Machine
}

func (f *Fleet) AllMachines() iter.Seq[*FleetLeaf] {
	return func(yield func(*FleetLeaf) bool) {
		for _, flakeEntry := range f.Flakes {
			flakeV := flakeEntry.Value
			if flakeV == nil {
				continue
			}

			for _, installableEntry := range flakeV.AllInstallables() {
				inst := installableEntry.Value
				if inst == nil {
					continue
				}

				for _, mach := range inst.Machines {
					if mach.Value != nil && !yield(&FleetLeaf{flakeV, inst, mach.Value}) {
						return
					}
				}
			}
		}
	}
}

func (f *Fleet) MachineCount() int {
	count := 0

	for range f.AllMachines() {
		count++
	}

	return count
}
