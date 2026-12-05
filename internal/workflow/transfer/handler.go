package transfer

import (
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/workflow/phaseops"
	"github.com/pkg/errors"
)

type Handler struct{}

func (Handler) ShouldSkip(fleetLeaf *fleet.FleetLeaf) bool {
	built := fleetLeaf.Installable.MetaBuild

	return built != nil && phaseops.CanSkipClosureCopy(fleetLeaf, *built, true)
}

func (Handler) RunPhase(exc *executioner.Executioner, fleetLeaf *fleet.FleetLeaf) error {
	// MetaBuild is produced by the Build phase; transfer without build
	// (e.g. --skip-phases=build) has no closure to copy.
	built := fleetLeaf.Installable.MetaBuild
	if built == nil || built.Closure == "" {
		return errors.New("transfer requires the build phase to have produced a closure")
	}

	return errors.Wrap(phaseops.CopyClosure(exc, fleetLeaf, *built, true), "transfer failed")
}
