package validate

import (
	"path/filepath"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/pkg/errors"
)

var (
	ErrPathValidation = errors.New("path validation errors")
)

func validatePaths(fleetConfig *fleet.Fleet, flags flags.ValidateFlags) error {
	var errs []string

	for fleetLeaf := range fleetConfig.AllMachines() {
		machine := fleetLeaf.Machine

		err := machine.ValidateSecretsPaths()
		if err != nil {
			errs = append(errs, err.Error())
		}

		if flags.Validate.BootstrapSecrets {
			err = machine.ValidateBootstrapSecretsPaths()
			if err != nil {
				errs = append(errs, err.Error())
			}
		}
	}

	errs = append(errs, validateHardwareConfigPathUniqueness(fleetConfig)...)

	if len(errs) > 0 {
		return errors.Wrapf(ErrPathValidation, "\n  - %s", strings.Join(errs, "\n  - "))
	}

	return nil
}

// validateHardwareConfigPathUniqueness rejects two machines writing the same
// hardware config: the file describes one machine's hardware, so a shared path
// is always a misconfiguration, and generation would silently overwrite it.
// Paths are compared in absolute form so two spellings of one file collide.
func validateHardwareConfigPathUniqueness(fleetConfig *fleet.Fleet) []string {
	var errs []string

	owner := map[string]string{}

	for fleetLeaf := range fleetConfig.AllMachines() {
		machine := fleetLeaf.Machine

		path := machine.HardwareConfig.Path
		if path == "" || !fleetLeaf.Installable.Preset.BootstrapsNixOS() {
			continue
		}

		absPath, err := filepath.Abs(path)
		if err != nil {
			errs = append(errs, machine.Xpath.String()+": invalid hardware_config.path "+path)

			continue
		}

		if other, taken := owner[absPath]; taken {
			errs = append(errs, other+" and "+machine.Xpath.String()+" both write hardware_config.path "+path)

			continue
		}

		owner[absPath] = machine.Xpath.String()
	}

	return errs
}
