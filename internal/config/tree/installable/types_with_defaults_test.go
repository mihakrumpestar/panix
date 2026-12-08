package installable

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type resolveFlakeInstallableTest struct {
	name       string
	outputType FlakeOutputType
	attrName   AttributeName
	preset     Preset
	want       string
}

var resolveFlakeInstallableTests = []resolveFlakeInstallableTest{
	{
		name:       "nixosConfigurations with build path",
		outputType: FlakeOutputType("nixosConfigurations"),
		attrName:   AttributeName("server1"),
		preset: Preset{
			BuildPath: "config.system.build.toplevel",
		},
		want: "nixosConfigurations.server1.config.system.build.toplevel",
	},
	{
		name:       "homeConfigurations with build path",
		outputType: FlakeOutputType("homeConfigurations"),
		attrName:   AttributeName("alice"),
		preset: Preset{
			BuildPath: "activationPackage",
		},
		want: "homeConfigurations.alice.activationPackage",
	},
	{
		name:       "systemConfigs with empty build path",
		outputType: FlakeOutputType("systemConfigs"),
		attrName:   AttributeName("myhost"),
		preset:     Preset{},
		want:       "systemConfigs.myhost",
	},
	{
		name:       "packages type omits type prefix - bare name",
		outputType: FlakeOutputType("packages"),
		attrName:   AttributeName("nixvim"),
		preset: Preset{
			OmitTypeFromAttrPath: true,
		},
		want: "nixvim",
	},
	{
		name:       "packages type with build path still omits type prefix",
		outputType: FlakeOutputType("packages"),
		attrName:   AttributeName("my-tool"),
		preset: Preset{
			OmitTypeFromAttrPath: true,
			BuildPath:            "some.subpath",
		},
		want: "my-tool.some.subpath",
	},
	{
		name:       "nixosConfigurations key with output_type_attr override uses override",
		outputType: FlakeOutputType("nixosConfigurations"),
		attrName:   AttributeName("server1"),
		preset: Preset{
			OutputTypeAttr: "nixosConf",
			BuildPath:      "config.system.build.toplevel",
		},
		want: "nixosConf.server1.config.system.build.toplevel",
	},
	{
		name:       "output_type_attr with empty build path",
		outputType: FlakeOutputType("homeConfigurations"),
		attrName:   AttributeName("alice"),
		preset: Preset{
			OutputTypeAttr: "homeConf",
		},
		want: "homeConf.alice",
	},
	{
		name:       "output_type_attr takes precedence over omit_type_from_attr_path",
		outputType: FlakeOutputType("packages"),
		attrName:   AttributeName("nixvim"),
		preset: Preset{
			OutputTypeAttr:       "packagesCustom",
			OmitTypeFromAttrPath: true,
			BuildPath:            "some.subpath",
		},
		want: "packagesCustom.nixvim.some.subpath",
	},
	{
		name:       "packages preset from defaults map produces bare name",
		outputType: FlakeOutputType("packages"),
		attrName:   AttributeName("default"),
		preset:     presets[FlakeOutputType("packages")],
		want:       "default",
	},
	{
		name:       "nixosConfigurations preset from defaults map",
		outputType: FlakeOutputType("nixosConfigurations"),
		attrName:   AttributeName("workstation"),
		preset:     presets[FlakeOutputType("nixosConfigurations")],
		want:       "nixosConfigurations.workstation.config.system.build.toplevel",
	},
	// darwinConfigurations — exercises the "system" build path suffix.
	{
		name:       "darwinConfigurations with build path",
		outputType: FlakeOutputType("darwinConfigurations"),
		attrName:   AttributeName("mymac"),
		preset: Preset{
			BuildPath: "system",
		},
		want: "darwinConfigurations.mymac.system",
	},
	// nixOnDroidConfigurations — exercises the dotted "build.activationPackage"
	// build path, which has a period and must be appended verbatim.
	{
		name:       "nixOnDroidConfigurations with dotted build path",
		outputType: FlakeOutputType("nixOnDroidConfigurations"),
		attrName:   AttributeName("myphone"),
		preset: Preset{
			BuildPath: "build.activationPackage",
		},
		want: "nixOnDroidConfigurations.myphone.build.activationPackage",
	},
	// Preset-from-defaults-map cases for the remaining types, mirroring the
	// existing nixosConfigurations/packages rows above. These ensure that
	// the values in the presets map actually resolve to the expected
	// attrpaths, not just the field-level assertions in presets_test.go.
	{
		name:       "darwinConfigurations preset from defaults map",
		outputType: FlakeOutputType("darwinConfigurations"),
		attrName:   AttributeName("mymac"),
		preset:     presets[FlakeOutputType("darwinConfigurations")],
		want:       "darwinConfigurations.mymac.system",
	},
	{
		name:       "homeConfigurations preset from defaults map",
		outputType: FlakeOutputType("homeConfigurations"),
		attrName:   AttributeName("alice"),
		preset:     presets[FlakeOutputType("homeConfigurations")],
		want:       "homeConfigurations.alice.activationPackage",
	},
	{
		name:       "nixOnDroidConfigurations preset from defaults map",
		outputType: FlakeOutputType("nixOnDroidConfigurations"),
		attrName:   AttributeName("myphone"),
		preset:     presets[FlakeOutputType("nixOnDroidConfigurations")],
		want:       "nixOnDroidConfigurations.myphone.build.activationPackage",
	},
	{
		name:       "maidConfigurations preset from defaults map keeps type key",
		outputType: FlakeOutputType("maidConfigurations"),
		attrName:   AttributeName("my-maid"),
		preset:     presets[FlakeOutputType("maidConfigurations")],
		want:       "maidConfigurations.my-maid",
	},
	// Custom-type preset (as declared under output_types) with
	// OmitTypeFromAttrPath set and no OutputTypeAttr: produces a bare name,
	// mirroring how a custom type can opt into the packages-style resolution.
	{
		name:       "custom type with omit_type_from_attr_path produces bare name",
		outputType: FlakeOutputType("colmenaConfigurations"),
		attrName:   AttributeName("server1"),
		preset: Preset{
			OmitTypeFromAttrPath: true,
		},
		want: "server1",
	},
	// Same custom-type preset combined with an OutputTypeAttr: the explicit
	// output_type_attr wins over omit_type_from_attr_path (same precedence as
	// the built-in packages row above).
	{
		name:       "custom type output_type_attr wins over omit_type_from_attr_path",
		outputType: FlakeOutputType("colmenaConfigurations"),
		attrName:   AttributeName("server1"),
		preset: Preset{
			OutputTypeAttr:       "colmena",
			OmitTypeFromAttrPath: true,
		},
		want: "colmena.server1",
	},
	{
		name:       "literal type and output keys with dots",
		outputType: "audit.systems",
		attrName:   "web.prod",
		preset:     Preset{BuildPath: "build.closure.drv"},
		want:       `"audit.systems"."web.prod".build.closure.drv`,
	},
	{
		name:       "preserve explicit attrpaths with quoted segments",
		outputType: "systemConfigs",
		attrName:   "web.prod",
		preset:     Preset{OutputTypeAttr: `systems."web.fleet"`, BuildPath: `config."build.path".drv`},
		want:       `systems."web.fleet"."web.prod".config."build.path".drv`,
	},
	{
		name:       "encode fragment special characters before Nix parses the attrpath",
		outputType: "packages",
		attrName:   `tool^%#\name`,
		preset:     Preset{OmitTypeFromAttrPath: true},
		want:       `"tool%5E%25%23%5Cname"`,
	},
}

func TestResolveFlakeInstallable(t *testing.T) {
	t.Parallel()

	for _, tt := range resolveFlakeInstallableTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := ResolveFlakeInstallable(tt.outputType, tt.attrName, tt.preset)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestPackagesPresetOmitsType verifies that the packages preset is configured
// to omit the type prefix, which is the fix for the bug where nix searched for
// "packages.<system>.packages.<name>" (doubled "packages").
func TestPackagesPresetOmitsType(t *testing.T) {
	t.Parallel()

	preset, ok := presets[FlakeOutputType("packages")]
	assert.True(t, ok, "packages preset should exist")
	assert.True(t, preset.OmitTypeFromAttrPath,
		"packages preset must set OmitTypeFromAttrPath to avoid doubled 'packages' in attrpath")
	assert.Empty(t, preset.BuildPath, "packages preset should have empty build path")
}
