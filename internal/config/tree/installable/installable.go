package installable

import (
	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/pkg/errors"
)

//nolint:lll
type Installable struct {
	attributes.Attributes

	Nix            nix.NixConfig                                                `json:"nix" desc:"Nix build and copy configuration"`
	BuildOn        string                                                       `json:"build_on,omitempty" desc:"Machine name to build on; leave unset to build locally"`
	Disabled       bool                                                         `json:"disabled,omitempty" desc:"Disable this installable"`
	User           string                                                       `json:"user,omitempty" desc:"Target user for activation. When set, commands run as this user via su -l, which requires SSHing as root (su -l would prompt for a password otherwise; system-level types elevate each command with the sudo program unless the target user is root, which is the default; a non-root target user needs passwordless sudo). If empty, uses the SSH username."`
	ActivationMode string                                                       `json:"activation_mode,omitempty" desc:"Activation mode (overrides preset default)"`
	Machines       *atomicorderedmap.AtomicOrderedMap[string, *machine.Machine] `json:"machines" validate:"required" desc:"Machines configuration"`

	// Internal
	Type      FlakeOutputType `json:"type" desc:"Flake output type (e.g. nixosConfigurations, homeConfigurations)"`
	Name      AttributeName   `json:"name" desc:"Attribute name (e.g. server1, alice)"`
	Preset    Preset          `json:"preset"`
	MetaBuild *MetaBuild      `json:"meta_build,omitempty"`
	Logs      *logs.Logs      `json:"logs,omitempty"`
}

type MetaBuild struct {
	Closure string `json:"closure,omitempty"`
	// StoreURL is the build's remote store, or empty for a local build.
	StoreURL string `json:"-"`
}

// ClosureRef returns the full flake installable for evaluating or building the closure.
func (i *Installable) ClosureRef(flakeURL string) string {
	return flakeURL + "#" + ResolveFlakeInstallable(i.Type, i.Name, i.Preset)
}

// RemoteBuilder resolves the exact configured builder in the filtered machine
// set, after SSH initialization. A nil builder with no error means a local build.
func (i *Installable) RemoteBuilder() (*machine.Machine, error) {
	if i.BuildOn == "" {
		return nil, nil //nolint:nilnil // An unset builder intentionally uses the local store.
	}

	var builder *machine.Machine
	if i.Machines != nil {
		builder, _ = i.Machines.Get(i.BuildOn)
	}

	if builder == nil || builder.Disabled {
		return nil, errors.Errorf("%s: build_on %q must name a machine in this installable after filtering", i.Xpath, i.BuildOn)
	}

	if !builder.SSH.IsInitialized() || builder.SSH.IsLocal() {
		return nil, errors.Errorf("%s: build_on %q requires a non-local SSH connection", i.Xpath, i.BuildOn)
	}

	return builder, nil
}

// Init takes the type and name from the topology, registers both as tags and
// uses a composite type/name xpath. The output type owns the entire preset.
func (i *Installable) Init(
	typeKey FlakeOutputType,
	nameKey string,
	parent *attributes.Attributes,
	customPresets CustomOutputTypes,
) {
	i.Type = typeKey
	i.Name = AttributeName(nameKey)
	i.Attributes.Init(nameKey, parent, typeKey.String())
	i.Nix.Init()

	preset, ok := presets[typeKey]
	if !ok && customPresets != nil {
		preset, _ = customPresets.Get(typeKey.String())
	}

	i.Preset = preset
	i.Logs = logs.New()
}
