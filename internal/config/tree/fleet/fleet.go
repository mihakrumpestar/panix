package fleet

import (
	"cmp"
	"iter"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
)

type Fleet struct {
	attributes.Attributes

	Flakes *atomicorderedmap.Dict[*flake.Flake] `json:"flakes"`

	// Internal
	Logs *logs.Logs `json:"logs,omitzero"`

	// Machine rows in topology order, reused by the progress/render caller.
	CacheMachineInfos []MachineInfo `json:"-"`
}

func (f *Fleet) Init() {
	f.Attributes.Init("", nil)
	f.Logs = logs.New()
}

// PostUnmarshalInit fills missing snapshot identities and restores derived state.
func (f *Fleet) PostUnmarshalInit() {
	f.RebuildPhaseXpaths()
	f.Logs.PostUnmarshalInit()

	for flakeKey, flakeV := range f.Flakes.All {
		if flakeV == nil {
			continue
		}

		flakeV.FillMissingIdentity(flakeKey, &f.Attributes)
		flakeV.RebuildPhaseXpaths()
		flakeV.Logs.PostUnmarshalInit()

		for typeKey, installableEntry := range flakeV.AllInstallables() {
			cfg := installableEntry.Value
			if cfg == nil {
				continue
			}

			cfg.FillMissingIdentity(installableEntry.Key, &flakeV.Attributes, typeKey)
			cfg.Name = cmp.Or(cfg.Name, installable.AttributeName(installableEntry.Key))
			cfg.Type = cmp.Or(cfg.Type, installable.FlakeOutputType(typeKey))
			cfg.RebuildPhaseXpaths()
			cfg.Logs.PostUnmarshalInit()

			for machineKey, mach := range cfg.Machines.All {
				if mach != nil {
					mach.FillMissingIdentity(machineKey, &cfg.Attributes)
					mach.PostUnmarshalInit()
				}
			}
		}
	}
}

func (f *Fleet) ResetState() {
	f.Logs.Clear()
	f.CacheMachineInfos = nil

	for _, flakeV := range f.Flakes.All {
		flakeV.Logs.Clear()

		for _, installableEntry := range flakeV.AllInstallables() {
			inst := installableEntry.Value
			inst.Logs.Clear()

			for _, mach := range inst.Machines.All {
				mach.Logs.Clear()
				mach.MetaInspect.Clear()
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

// AllMachines visits non-nil machine leaves in topology order.
// The maps being traversed are read-locked while yielding. Do not call their methods inside the loop.
func (f *Fleet) AllMachines() iter.Seq[*FleetLeaf] {
	return func(yield func(*FleetLeaf) bool) {
		for _, flakeV := range f.Flakes.All {
			if flakeV == nil {
				continue
			}

			for _, installableEntry := range flakeV.AllInstallables() {
				inst := installableEntry.Value
				if inst == nil {
					continue
				}

				for _, mach := range inst.Machines.All {
					if mach != nil && !yield(&FleetLeaf{flakeV, inst, mach}) {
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
