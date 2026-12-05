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

	for _, flakeEntry := range f.Flakes {
		for _, entry := range flakeEntry.Value.AllInstallables() {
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

	for _, peer := range out.Machines {
		mach := peer.Value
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
			"%s: build_on %q cannot deploy to local peer %q%s; omit build_on or split local and remote targets into separate installables",
			out.Xpath, out.BuildOn, peer.Key, via,
		))
	}

	return errs
}

// validateOutputTypes checks that every installable output type is either a
// built-in type (IsKnown) or declared under output_types, and that the
// declared custom types are well-formed: they must not collide with a built-in
// name, must declare whether they are system-level, and must declare an
// activation default mode when they declare supported activation modes. When
// both modes and a default mode are declared, the default must be one of the
// supported modes, and set_profile: true requires a profile_path. A declared
// bootstrap_mode must name a BootstrapMode ('nixos' additionally requires
// system_level: true and the NixOS system toplevel build_path).
func validateOutputTypes(fleetConfig *fleet.Fleet, declaredPresets installablepkg.CustomOutputTypes) error {
	errs := validateDeclaredPresets(declaredPresets)

	for _, flakeEntry := range fleetConfig.Flakes {
		for typeKey, entry := range flakeEntry.Value.AllInstallables() {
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

	if declared != nil {
		if _, ok := declared.Get(typ.String()); ok {
			return nil
		}
	}

	types := installablepkg.KnownOutputTypes()

	names := make([]string, len(types))
	for i, t := range types {
		names[i] = t.String()
	}

	slices.Sort(names)

	return errors.Errorf("unknown output type '%s', known types: %s. "+
		"Custom output types can be declared under 'output_types'", typ, strings.Join(names, ", "))
}

// validateDeclaredPresets checks that the custom output types declared under
// output_types are well-formed, returning the accumulated error messages: a
// declared type must not collide with a built-in name, must set 'system_level',
// and must declare 'activation_default_mode' when it declares supported
// activation modes (the default must be one of the supported modes).
// set_profile: true requires a profile_path. Entries in
// activation_non_mutating_modes and activation_profile_skip_modes must be
// declared in activation_supported_modes. bootstrap_mode must name a
// BootstrapMode; 'nixos' mirrors the built-in invariant (system-level and the
// NixOS system toplevel build path), 'nix-install' has no extra requirements.
func validateDeclaredPresets(declaredPresets installablepkg.CustomOutputTypes) []string {
	var errs []string

	declaredPresets.ForEach(func(typeKey string, preset installablepkg.Preset) bool {
		typ := installablepkg.FlakeOutputType(typeKey)
		if typ.IsKnown() {
			errs = append(errs, fmt.Sprintf("output_types: '%s' collides with a built-in output type", typ))
		}

		if preset.IsSystemLevel == nil {
			errs = append(errs, fmt.Sprintf("output_types: '%s' must set 'system_level'", typ))
		}

		// ActivationDefaultMode drives the rollback activation mode for the
		// type, so declaring supported modes without a default would leave
		// rollback unable to pick one. When both are declared, the default
		// must be one of the supported modes, otherwise activation would
		// request a mode the type does not support.
		if len(preset.ActivationModes) > 0 {
			if preset.ActivationDefaultMode == "" {
				errs = append(errs, fmt.Sprintf(
					"output_types: '%s' declares activation_supported_modes but not activation_default_mode, "+
						"set activation_default_mode to one of the supported modes",
					typ,
				))
			} else if !slices.Contains(preset.ActivationModes, preset.ActivationDefaultMode) {
				errs = append(errs, fmt.Sprintf(
					"output_types: '%s' activation_default_mode '%s' is not in activation_supported_modes",
					typ, preset.ActivationDefaultMode,
				))
			}
		}

		// set_profile: true only makes sense with a profile path to set; a
		// type that sets a profile must know where to set it.
		if preset.SetProfile != nil && *preset.SetProfile && preset.ProfilePath == "" {
			errs = append(errs, fmt.Sprintf("output_types: '%s' declares set_profile: true but has no profile_path", typ))
		}

		errs = append(errs, validateDeclaredBootstrapMode(typ, preset)...)

		// The mode semantic lists reference modes the activation script
		// understands; entries outside activation_supported_modes would
		// silently never match at runtime.
		errs = append(errs, validateModeSubset(typ, preset.NonMutatingModes, preset.ActivationModes, "activation_non_mutating_modes")...)
		errs = append(errs, validateModeSubset(typ, preset.ProfileSkipModes, preset.ActivationModes, "activation_profile_skip_modes")...)

		return true
	})

	return errs
}

// validateDeclaredBootstrapMode checks the declared bootstrap_mode of a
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
			"output_types: '%s' bootstrap_mode '%s' is not a valid bootstrap mode, must be one of '%s' or '%s' (or empty to disable bootstrap)",
			typ, preset.Bootstrap, installablepkg.BootstrapNixOS, installablepkg.BootstrapNixInstall,
		)}
	}

	if preset.Bootstrap != installablepkg.BootstrapNixOS {
		return errs
	}

	if !preset.IsSystemLevelValue() {
		errs = append(errs, fmt.Sprintf(
			"output_types: '%s' bootstrap_mode '%s' requires system_level: true (bootstrap needs root)",
			typ, installablepkg.BootstrapNixOS,
		))
	}

	// The NixOS bootstrap runs nixos-install on the built system closure and
	// resolves the disko script under the same output, so the output must be
	// a standard NixOS system evaluation.
	if preset.BuildPath != installablepkg.NixOSSystemBuildPath {
		errs = append(errs, fmt.Sprintf(
			"output_types: '%s' bootstrap_mode '%s' requires build_path '%s' "+
				"(the NixOS bootstrap runs nixos-install on the built system closure and resolves %s under the same output, "+
				"so the output must be a standard NixOS system evaluation)",
			typ, installablepkg.BootstrapNixOS, installablepkg.NixOSSystemBuildPath, installablepkg.NixOSDiskoScriptPath,
		))
	}

	return errs
}

// validateModeSubset checks that every entry of a mode semantic list
// (e.g. activation_non_mutating_modes) is declared in the type's supported
// activation modes, returning an error message per offending entry.
func validateModeSubset(typ installablepkg.FlakeOutputType, modes, supportedModes []string, listName string) []string {
	var errs []string

	for _, mode := range modes {
		if !slices.Contains(supportedModes, mode) {
			errs = append(errs, fmt.Sprintf(
				"output_types: '%s' %s entry '%s' is not in activation_supported_modes",
				typ, listName, mode,
			))
		}
	}

	return errs
}
