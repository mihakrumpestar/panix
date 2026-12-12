package installable

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/stretchr/testify/assert"
)

func TestInitUsesWholeBuiltInPreset(t *testing.T) {
	t.Parallel()

	for _, typ := range KnownOutputTypes() {
		t.Run(typ.String(), func(t *testing.T) {
			t.Parallel()

			var parent attributes.Attributes
			parent.Init("lab", nil)

			// An existing preset (e.g. from a decoded snapshot) must not
			// override fields if initializing against a live type registry.
			out := &Installable{Preset: Preset{BuildPath: "stale.path", ActivationDefaultMode: "stale"}}
			out.Init(typ, "config", &parent, nil)

			assert.Equal(t, presets[typ], out.Preset)
			assert.Equal(t, typ, out.Type)
			assert.Equal(t, AttributeName("config"), out.Name)
			assert.Equal(t, "lab/"+typ.String()+"/config", out.Xpath.String())
		})
	}
}

func TestInitUsesWholeCustomPreset(t *testing.T) {
	t.Parallel()

	declared := Preset{
		OutputTypeAttr:        "nixosConfigurations",
		BuildPath:             NixOSSystemBuildPath,
		ProfilePath:           "/nix/var/nix/profiles/system",
		SetProfile:            new(true),
		IsSystemLevel:         new(true),
		ActivationPath:        "bin/switch-to-configuration",
		ActivationModes:       []string{"switch", "boot"},
		NonMutatingModes:      []string{"boot"},
		ProfileSkipModes:      []string{"boot"},
		ActivationDefaultMode: "switch",
		Bootstrap:             BootstrapNixOS,
	}
	types := atomicorderedmap.DictFromPairs(atomicorderedmap.Pair[string, Preset]{Key: "custom", Value: declared})

	out := &Installable{Preset: Preset{
		OutputTypeAttr:        "unexpected",
		ActivationDefaultMode: "boot",
		IsSystemLevel:         new(false),
		Bootstrap:             BootstrapNixInstall,
	}}
	out.Init("custom", "cfg0", nil, types)

	assert.Equal(t, declared, out.Preset, "installable values must not merge into a type's preset")
}
