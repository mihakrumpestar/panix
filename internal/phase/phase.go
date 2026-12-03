package phase

import (
	"slices"

	"github.com/pkg/errors"
)

var (
	ErrAllPhasesSkipped = errors.New("all phases skipped")
	ErrInspectRequired  = errors.New("inspect phase required")
	ErrBuildRequired    = errors.New("build phase required")
	ErrUnknownPhase     = errors.New("unknown phase")
)

type Phase string

const (
	Inspect        Phase = "inspect"
	HardwareConfig Phase = "hardware-config"
	Build          Phase = "build"
	Bootstrap      Phase = "bootstrap"
	Transfer       Phase = "transfer"
	Secrets        Phase = "secrets"
	Activate       Phase = "activate"
	Rollback       Phase = "rollback"
)

func (p Phase) String() string {
	return string(p)
}

// PhasesInOrder lists all known phases in build-log display order.
func PhasesInOrder() []Phase {
	return []Phase{Inspect, HardwareConfig, Bootstrap, Build, Transfer, Secrets, Activate, Rollback}
}

// ValidateSkipPhases checks skip names without selecting a workflow.
func ValidateSkipPhases(skipPhases []Phase) error {
	knownPhases := PhasesInOrder()
	for _, p := range skipPhases {
		if !slices.Contains(knownPhases, p) {
			return errors.Wrapf(ErrUnknownPhase, "invalid skip_phases entry %q", p)
		}
	}

	return nil
}

// ApplySkips removes already-validated skip names from an ordered command plan
// and checks the dependencies of the remaining phases.
func ApplySkips(plan, skipPhases []Phase) ([]Phase, error) {
	var remaining []Phase

	for _, p := range plan {
		if !slices.Contains(skipPhases, p) {
			remaining = append(remaining, p)
		}
	}

	if len(remaining) == 0 {
		return nil, ErrAllPhasesSkipped
	}

	hasInspect := slices.Contains(remaining, Inspect)
	hasBuild := slices.Contains(remaining, Build)

	for _, current := range remaining {
		switch {
		case !hasInspect && current != Build:
			// Only Build is safe without knowing whether a target is already installed.
			return nil, errors.Wrapf(ErrInspectRequired, "cannot run %s without inspect", current)
		case !hasBuild && (current == Transfer || current == Activate):
			return nil, errors.Wrapf(ErrBuildRequired, "cannot run %s without build", current)
		}
	}

	return remaining, nil
}
