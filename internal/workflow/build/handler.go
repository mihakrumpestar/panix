package build

import (
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/workflow/phaseops"
	"github.com/pkg/errors"
)

type Handler struct {
	OutLinks phaseops.OutLinks
}

func (h Handler) RunPhase(exc *executioner.Executioner, fleetLeaf *fleet.FleetLeaf) error {
	installables := []string{fleetLeaf.Installable.ClosureRef(fleetLeaf.Flake.URL)}

	built, err := phaseops.BuildInstallable(exc, fleetLeaf, installables, "system closure", h.OutLinks.ClosurePath(fleetLeaf.Installable))
	if err != nil {
		return errors.Wrap(err, "system closure build failed")
	}

	fleetLeaf.Installable.MetaBuild = &built

	return nil
}
