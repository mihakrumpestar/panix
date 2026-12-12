package validate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/pkg/errors"
)

// Deployment checks the selected fleet after flags and SSH are resolved.
// Nix validates project shape; only the selected deployment is checked here.
func Deployment(
	fleetConfig *fleet.Fleet,
	outputTypes installablepkg.CustomOutputTypes,
	effective *flags.Flags,
) error {
	err := validateOutputTypes(fleetConfig, outputTypes)
	if err != nil {
		return errors.Wrap(err, "invalid output type configuration")
	}

	err = validateResolvedValues(fleetConfig, effective)
	if err != nil {
		return err
	}

	err = validateBuilders(fleetConfig)
	if err != nil {
		return errors.Wrap(err, "invalid builder configuration")
	}

	err = validatePaths(fleetConfig, effective.ValidateFlags)
	if err != nil {
		return err
	}

	if effective.Validate.Flakes {
		err = validateFlakes(fleetConfig, effective.Runtime.FlakeValidationTimeout.Duration())
		if err != nil {
			return errors.Wrap(err, "invalid flakes configuration")
		}
	}

	return nil
}

func validateBuilders(f *fleet.Fleet) error {
	var errs []string

	for _, flk := range f.Flakes.All {
		for _, entry := range flk.AllInstallables() {
			out := entry.Value
			if out == nil {
				continue
			}

			builder, err := out.RemoteBuilder()
			if err != nil {
				errs = append(errs, err.Error())
			} else if builder != nil {
				errs = append(errs, validateRemoteBuildPeers(out)...)
			}
		}
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}

	return nil
}

// validateRemoteBuildPeers rejects targets that can use a local connection:
// a remote build does not put the closure into their local store.
func validateRemoteBuildPeers(out *installablepkg.Installable) []string {
	var errs []string

	for name, mach := range out.Machines.All {
		if mach == nil {
			continue
		}

		var via string

		if !mach.SSH.IsLocal() {
			if !mach.Bootstrap.SSH.IsInitialized() || !mach.Bootstrap.SSH.IsLocal() {
				continue
			}

			via = " via bootstrap.ssh"
		}

		errs = append(errs, fmt.Sprintf(
			"%s: buildOn %q cannot deploy to local peer %q%s; omit buildOn or split local and remote targets into separate installables",
			out.Xpath, out.BuildOn, name, via,
		))
	}

	return errs
}

// validateOutputTypes checks that every installable output type is either a
// built-in type (IsKnown) or declared under outputTypes, and that the
// declared custom types are well-formed: they must not collide with a built-in
// name, must declare whether they are system-level, and must declare an
// activation default mode when they declare supported activation modes. When
// both modes and a default mode are declared, the default must be one of the
// supported modes, and setProfile = true requires a profilePath. A declared
// bootstrapMode must name a BootstrapMode ('nixos' additionally requires
// systemLevel = true and the NixOS system toplevel buildPath).
func validateOutputTypes(fleetConfig *fleet.Fleet, declaredPresets installablepkg.CustomOutputTypes) error {
	errs := validateDeclaredPresets(declaredPresets)

	for _, flk := range fleetConfig.Flakes.All {
		for typeKey, entry := range flk.AllInstallables() {
			out := entry.Value
			if out == nil {
				continue
			}

			err := OutputType(installablepkg.FlakeOutputType(typeKey), declaredPresets)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %s", out.Xpath, err))
			}
		}
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}

	return nil
}

// OutputType checks the type key without validating activation policy.
func OutputType(typ installablepkg.FlakeOutputType, declared installablepkg.CustomOutputTypes) error {
	if typ.IsKnown() {
		return nil
	}

	if _, ok := declared.Get(typ.String()); ok {
		return nil
	}

	return errors.Errorf("unknown output type '%s', known types: %s. "+
		"Custom output types can be declared under 'outputTypes'", typ, strings.Join(installablepkg.KnownOutputTypeNames(), ", "))
}

// validateDeclaredPresets checks that the custom output types declared under
// outputTypes are well-formed, returning the accumulated error messages: a
// declared type must not collide with a built-in name, must set 'systemLevel',
// and must declare 'activationDefaultMode' when it declares supported
// activation modes (the default must be one of the supported modes).
// setProfile = true requires a profilePath. Entries in
// activationNonMutatingModes and activationProfileSkipModes must be
// declared in activationSupportedModes. bootstrapMode must name a
// BootstrapMode; 'nixos' mirrors the built-in invariant (system-level and the
// NixOS system toplevel build path), 'nix-install' has no extra requirements.
func validateDeclaredPresets(declaredPresets installablepkg.CustomOutputTypes) []string {
	var errs []string

	for name, preset := range declaredPresets.All {
		typ := installablepkg.FlakeOutputType(name)

		if typ.IsKnown() {
			errs = append(errs, fmt.Sprintf("outputTypes: '%s' collides with a built-in output type", typ))
		}

		if preset.IsSystemLevel == nil {
			errs = append(errs, fmt.Sprintf("outputTypes: '%s' must set 'systemLevel'", typ))
		}

		// ActivationDefaultMode drives the rollback activation mode for the
		// type, so declaring supported modes without a default would leave
		// rollback unable to pick one. When both are declared, the default
		// must be one of the supported modes, otherwise activation would
		// request a mode the type does not support.
		if len(preset.ActivationModes) > 0 {
			if preset.ActivationDefaultMode == "" {
				errs = append(errs, fmt.Sprintf(
					"outputTypes: '%s' declares activationSupportedModes but not activationDefaultMode, "+
						"set activationDefaultMode to one of the supported modes",
					typ,
				))
			} else if !slices.Contains(preset.ActivationModes, preset.ActivationDefaultMode) {
				errs = append(errs, fmt.Sprintf(
					"outputTypes: '%s' activationDefaultMode '%s' is not in activationSupportedModes",
					typ, preset.ActivationDefaultMode,
				))
			}
		}

		// setProfile = true only makes sense with a profile path to set; a
		// type that sets a profile must know where to set it.
		if preset.SetProfile != nil && *preset.SetProfile && preset.ProfilePath == "" {
			errs = append(errs, fmt.Sprintf("outputTypes: '%s' declares setProfile = true but has no profilePath", typ))
		}

		errs = append(errs, validateDeclaredBootstrapMode(typ, preset)...)

		// The mode semantic lists reference modes the activation script
		// understands; entries outside activationSupportedModes would
		// silently never match at runtime.
		errs = append(errs, validateModeSubset(typ, preset.NonMutatingModes, preset.ActivationModes, "activationNonMutatingModes")...)
		errs = append(errs, validateModeSubset(typ, preset.ProfileSkipModes, preset.ActivationModes, "activationProfileSkipModes")...)
	}

	return errs
}

// validateDeclaredBootstrapMode checks the declared bootstrapMode of a
// custom output type, returning an error message per violated rule: the mode
// must name one of the BootstrapMode constants (the empty default disables
// bootstrap), 'nixos' mirrors the built-in NixOS invariant (system-level
// because kexec, disko and nixos-install need root, and the standard NixOS
// system toplevel build path), while 'nix-install' works on any type.
func validateDeclaredBootstrapMode(typ installablepkg.FlakeOutputType, preset installablepkg.Preset) []string {
	var errs []string

	switch preset.Bootstrap {
	case installablepkg.BootstrapNone, installablepkg.BootstrapNixOS, installablepkg.BootstrapNixInstall:
		// Valid bootstrap mode.
	default:
		return []string{fmt.Sprintf(
			"outputTypes: '%s' bootstrapMode '%s' is not a valid bootstrap mode, must be one of '%s' or '%s' (or empty to disable bootstrap)",
			typ, preset.Bootstrap, installablepkg.BootstrapNixOS, installablepkg.BootstrapNixInstall,
		)}
	}

	if preset.Bootstrap != installablepkg.BootstrapNixOS {
		return errs
	}

	if !preset.IsSystemLevelValue() {
		errs = append(errs, fmt.Sprintf(
			"outputTypes: '%s' bootstrapMode '%s' requires systemLevel = true (bootstrap needs root)",
			typ, installablepkg.BootstrapNixOS,
		))
	}

	// The NixOS bootstrap runs nixos-install on the built system closure and
	// resolves the disko script under the same output, so the output must be
	// a standard NixOS system evaluation.
	if preset.BuildPath != installablepkg.NixOSSystemBuildPath {
		errs = append(errs, fmt.Sprintf(
			"outputTypes: '%s' bootstrapMode '%s' requires buildPath '%s' "+
				"(the NixOS bootstrap runs nixos-install on the built system closure and resolves %s under the same output, "+
				"so the output must be a standard NixOS system evaluation)",
			typ, installablepkg.BootstrapNixOS, installablepkg.NixOSSystemBuildPath, installablepkg.NixOSDiskoScriptPath,
		))
	}

	return errs
}

// validateModeSubset checks that every entry of a mode semantic list
// (e.g. activationNonMutatingModes) is declared in the type's supported
// activation modes, returning an error message per offending entry.
func validateModeSubset(typ installablepkg.FlakeOutputType, modes, supportedModes []string, listName string) []string {
	var errs []string

	for _, mode := range modes {
		if !slices.Contains(supportedModes, mode) {
			errs = append(errs, fmt.Sprintf(
				"outputTypes: '%s' %s entry '%s' is not in activationSupportedModes",
				typ, listName, mode,
			))
		}
	}

	return errs
}
