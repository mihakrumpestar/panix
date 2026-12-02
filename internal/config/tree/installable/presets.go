package installable

import (
	"cmp"
	"slices"

	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
)

// CustomOutputTypes maps user-declared custom flake output type names to their
// presets from the top-level output_types configuration.
type CustomOutputTypes = *atomicorderedmap.AtomicOrderedMap[string, Preset]

// BootstrapMode selects how a preset's targets are bootstrapped.
type BootstrapMode string

const (
	// BootstrapNone: no bootstrap support. Built-in types always have a
	// mode; custom output types stay here unless their output_types
	// declaration opts in via bootstrap_mode.
	BootstrapNone BootstrapMode = ""
	// BootstrapNixOS: full NixOS bootstrap (kexec, disko, nixos-install).
	BootstrapNixOS BootstrapMode = "nixos"
	// BootstrapNixInstall: install Nix via the installer when the target lacks it.
	BootstrapNixInstall BootstrapMode = "nix-install"
)

// Preset defines the build path, activation mechanism, profile management and
// bootstrap behavior for a FlakeOutputType. An installable uses its type's
// preset unchanged.
//
//nolint:lll
type Preset struct {
	OutputTypeAttr        string   `json:"output_type_attr,omitempty" desc:"Top-level flake output attribute used in the attrpath (defaults to the output type key)"`
	BuildPath             string   `json:"build_path,omitempty" desc:"Build path within the flake output"`
	ProfilePath           string   `json:"profile_path,omitempty" desc:"Nix profile path"`
	ActivationPath        string   `json:"activation_path,omitempty" desc:"Activation script path in the closure"`
	SetProfile            *bool    `json:"set_profile,omitempty" desc:"Run nix-env --profile --set before activation"`
	ActivationModes       []string `json:"activation_supported_modes,omitempty" desc:"Activation modes"`
	NonMutatingModes      []string `json:"activation_non_mutating_modes,omitempty" desc:"Activation modes that do not mutate the target system (auto rollback is skipped for these modes)"`
	ProfileSkipModes      []string `json:"activation_profile_skip_modes,omitempty" desc:"Activation modes that skip setting the profile before activation (the activation runs against the passed closure without switching the profile to it)"`
	ActivationDefaultMode string   `json:"activation_default_mode,omitempty" desc:"Default activation mode"`

	IsSystemLevel        *bool         `json:"system_level,omitempty" desc:"System-level (root) vs user-level"`
	Bootstrap            BootstrapMode `json:"bootstrap_mode,omitempty" desc:"Bootstrap mode for this output type: 'nixos' (full NixOS bootstrap) or 'nix-install' (install Nix on targets that lack it); empty disables bootstrap"`
	OmitTypeFromAttrPath bool          `json:"omit_type_from_attr_path,omitempty" desc:"Omit output type from attrpath (for packages where nix auto-resolves bare names)"`

	// Docs-only presentation metadata for the generated output-type tables;
	// custom types leave these empty and are never listed.
	DocOrder      int    `json:"-"`
	DocDeploys    string `json:"-"`
	DocActivation string `json:"-"`
}

// IsSystemLevelValue treats nil (not declared) as user level.
func (p Preset) IsSystemLevelValue() bool {
	return p.IsSystemLevel != nil && *p.IsSystemLevel
}

// BootstrapsNixOS reports whether the preset bootstraps a full NixOS system
// (kexec, disko, nixos-install).
func (p Preset) BootstrapsNixOS() bool {
	return p.Bootstrap == BootstrapNixOS
}

// BootstrapsNix reports whether the preset bootstraps Nix itself, via the
// installer, on targets that lack it.
func (p Preset) BootstrapsNix() bool {
	return p.Bootstrap == BootstrapNixInstall
}

// IsBootstrappable reports whether the preset supports any bootstrap mode.
func (p Preset) IsBootstrappable() bool {
	return p.Bootstrap != BootstrapNone
}

//nolint:mnd
var presets = map[FlakeOutputType]Preset{
	FlakeOutputType("nixosConfigurations"): {
		BuildPath:             NixOSSystemBuildPath,
		ProfilePath:           "/nix/var/nix/profiles/system",
		SetProfile:            new(true),
		IsSystemLevel:         new(true),
		ActivationPath:        "bin/switch-to-configuration",
		ActivationModes:       []string{"switch", "boot", "test", "dry-activate"},
		ProfileSkipModes:      []string{"test", "dry-activate"},
		NonMutatingModes:      []string{"dry-activate"},
		ActivationDefaultMode: "switch",
		Bootstrap:             BootstrapNixOS,

		DocOrder:      1,
		DocDeploys:    "[NixOS](https://nixos.org/manual/nixos/stable/) system",
		DocActivation: "`switch-to-configuration` (only built-in type that supports NixOS bootstrap)",
	},
	FlakeOutputType("darwinConfigurations"): {
		BuildPath:      "system",
		ProfilePath:    "/nix/var/nix/profiles/system",
		SetProfile:     new(true),
		IsSystemLevel:  new(true),
		ActivationPath: "activate",
		Bootstrap:      BootstrapNixInstall,

		DocOrder:      2,
		DocDeploys:    "[nix-darwin](https://github.com/nix-darwin/nix-darwin) (macOS)",
		DocActivation: "`activate` script",
	},
	FlakeOutputType("systemConfigs"): {
		BuildPath:      "",
		ProfilePath:    "/nix/var/nix/profiles/system-manager-profiles",
		SetProfile:     new(true),
		IsSystemLevel:  new(true),
		ActivationPath: "bin/activate",
		Bootstrap:      BootstrapNixInstall,

		DocOrder:      3,
		DocDeploys:    "[system-manager](https://github.com/numtide/system-manager)",
		DocActivation: "`bin/activate`",
	},
	FlakeOutputType("homeConfigurations"): {
		BuildPath:      "activationPackage",
		ProfilePath:    "~/.local/state/nix/profiles/home-manager",
		IsSystemLevel:  new(false),
		ActivationPath: "activate",
		Bootstrap:      BootstrapNixInstall,

		DocOrder:      4,
		DocDeploys:    "[home-manager](https://github.com/nix-community/home-manager)",
		DocActivation: "`activationPackage/activate`",
	},
	FlakeOutputType("nixOnDroidConfigurations"): {
		BuildPath:      "build.activationPackage",
		ProfilePath:    "~/.local/state/nix/profiles/nix-on-droid",
		IsSystemLevel:  new(false),
		ActivationPath: "activate",
		Bootstrap:      BootstrapNixInstall,

		DocOrder:      5,
		DocDeploys:    "[Nix-on-Droid](https://github.com/nix-community/nix-on-droid)",
		DocActivation: "`activate` script",
	},
	FlakeOutputType("packages"): {
		BuildPath:            "",
		IsSystemLevel:        new(false),
		OmitTypeFromAttrPath: true,
		Bootstrap:            BootstrapNixInstall,

		DocOrder:      6,
		DocDeploys:    "[Arbitrary packages](/guides/packages/)",
		DocActivation: "`nix profile add` (nix profile install under Lix)",
	},
	// User-defined output convention for nix-maid (https://codeberg.org/viperML/nix-maid)
	// configuration bundles; activated via bin/activate in the closure.
	FlakeOutputType("maidConfigurations"): {
		IsSystemLevel:  new(false),
		ActivationPath: "bin/activate",
		Bootstrap:      BootstrapNixInstall,

		DocOrder:      7,
		DocDeploys:    "[nix-maid](https://codeberg.org/viperML/nix-maid)",
		DocActivation: "`bin/activate`",
	},
}

// OutputTypeTableRow is one row of the generated output-type tables.
type OutputTypeTableRow struct {
	Type       string
	Deploys    string
	Activation string
}

// OutputTypeTable returns the built-in output types for the generated README
// and docs tables, ordered by DocOrder with the type name as a tiebreaker.
func OutputTypeTable() []OutputTypeTableRow {
	rows := make([]OutputTypeTableRow, 0, len(presets))

	for typ, preset := range presets {
		rows = append(rows, OutputTypeTableRow{
			Type:       string(typ),
			Deploys:    preset.DocDeploys,
			Activation: preset.DocActivation,
		})
	}

	slices.SortFunc(rows, func(a, b OutputTypeTableRow) int {
		orderA := presets[FlakeOutputType(a.Type)].DocOrder
		orderB := presets[FlakeOutputType(b.Type)].DocOrder

		return cmp.Or(cmp.Compare(orderA, orderB), cmp.Compare(a.Type, b.Type))
	})

	return rows
}

var knownOutputTypes = func() []FlakeOutputType {
	types := make([]FlakeOutputType, 0, len(presets))
	for t := range presets {
		types = append(types, t)
	}

	return types
}()

func KnownOutputTypes() []FlakeOutputType {
	return knownOutputTypes
}

func (t FlakeOutputType) IsKnown() bool {
	_, ok := presets[t]

	return ok
}

// ActivationModes returns nixosConfigurations modes, feeding the bare
// activation_mode CLI completion.
func ActivationModes() []string {
	return presets[FlakeOutputType("nixosConfigurations")].ActivationModes
}
