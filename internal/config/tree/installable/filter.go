package installable

import (
	"slices"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/rs/zerolog/log"
)

// Filter removes machines from this installable that are disabled or don't
// match the requested tags.
func (i *Installable) Filter(flags flags.Flags) {
	i.Machines.DeleteFunc(func(name string, mach *machine.Machine) bool {
		if mach == nil {
			return true
		}

		if mach.Disabled || !machineMatchesTags(mach, flags.Tags) {
			log.Debug().Bool("disabled", mach.Disabled).
				Strs("tags", mach.Tags).
				Strs("implicit_tags", mach.ImplicitTags).
				Msgf("deleting machine %s", name)

			return true
		}

		return false
	})
}

// Helpers

func machineMatchesTags(mach *machine.Machine, filterTags []string) bool {
	if len(filterTags) == 0 {
		return true
	}

	for _, filterTag := range filterTags {
		if slices.Contains(mach.ImplicitTags, filterTag) || slices.Contains(mach.Tags, filterTag) {
			return true
		}
	}

	return false
}
