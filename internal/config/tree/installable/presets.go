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
type Preset struct {
	OutputTypeAttr        string   `json:"output_type_attr,omitempty"`
	BuildPath             string   `json:"build_path,omitempty"`
	ProfilePath           string   `json:"profile_path,omitempty"`
	ActivationPath        string   `json:"activation_path,omitempty"`
	SetProfile            *bool    `json:"set_profile,omitempty"`
	ActivationModes       []string `json:"activation_supported_modes,omitempty"`
	NonMutatingModes      []string `json:"activation_non_mutating_modes,omitempty"`
	ProfileSkipModes      []string `json:"activation_profile_skip_modes,omitempty"`
	ActivationDefaultMode string   `json:"activation_default_mode,omitempty"`

	IsSystemLevel        *bool         `json:"system_level,omitempty"`
	Bootstrap            BootstrapMode `json:"bootstrap_mode,omitempty"`
	OmitTypeFromAttrPath bool          `json:"omit_type_from_attr_path,omitempty"`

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
		DocDeploys:    "[Arbitrary packages](https://panix.xyz/guides/packages/)",
		DocActivation: "`nix profile add` or `nix profile install` (target-dependent)",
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

// KnownOutputTypeNames returns the sorted built-in keys for config evaluation and diagnostics.
func KnownOutputTypeNames() []string {
	names := make([]string, len(knownOutputTypes))

	for i, typ := range knownOutputTypes {
		names[i] = typ.String()
	}

	slices.Sort(names)

	return names
}

func (t FlakeOutputType) IsKnown() bool {
	_, ok := presets[t]

	return ok
}

// ResolvePreset returns the built-in or declared preset. An unknown type has
// no preset; deployment validation handles that separately.
func (t FlakeOutputType) ResolvePreset(declared CustomOutputTypes) Preset {
	preset, ok := presets[t]
	if !ok && declared != nil {
		preset, _ = declared.Get(t.String())
	}

	return preset
}

// ActivationModes returns nixosConfigurations modes, feeding the bare
// activation_mode CLI completion.
func ActivationModes() []string {
	return presets[FlakeOutputType("nixosConfigurations")].ActivationModes
}
