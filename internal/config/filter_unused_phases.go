package config

import (
	"slices"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type optionalPhases struct {
	Secrets   bool
	Bootstrap bool
}

func (c *Config) FilterOutUnusedPhases() {
	hasRequiredPhases := hasRequiredPhases(c.Fleet)

	c.Phases = slices.DeleteFunc(slices.Clone(c.Phases), func(p phase.Phase) bool {
		return (p == phase.Secrets && !hasRequiredPhases.Secrets) ||
			(p == phase.Bootstrap && !hasRequiredPhases.Bootstrap)
	})
}

func hasRequiredPhases(f *fleet.Fleet) optionalPhases {
	var has optionalPhases

	for fleetLeaf := range f.AllMachines() {
		mach := fleetLeaf.Machine
		has.Secrets = has.Secrets || len(mach.Secrets) > 0

		preset := &fleetLeaf.Installable.Preset
		bootstrap := &mach.Bootstrap
		// Destructive NixOS bootstrap needs explicit intent; installing Nix is
		// additive and can start automatically unless disabled. Hook commands
		// run within a bootstrap and never trigger one.
		has.Bootstrap = has.Bootstrap || (preset.IsBootstrappable() &&
			(bootstrap.SSH.IsInitialized() || bootstrap.ForceBootstrap ||
				(preset.BootstrapsNix() && !bootstrap.DisableNixInstall)))

		if has.Secrets && has.Bootstrap {
			break
		}
	}

	return has
}
