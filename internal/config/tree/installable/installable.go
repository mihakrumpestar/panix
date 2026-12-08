package installable

import (
	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/pkg/errors"
)

type Installable struct {
	attributes.Attributes

	Nix            nix.NixConfig                  `json:"nix"`
	BuildOn        string                         `json:"build_on,omitempty"`
	User           string                         `json:"user,omitempty"`
	ActivationMode string                         `json:"activation_mode,omitempty"`
	Machines       tree.Entries[*machine.Machine] `json:"machines"`

	// Internal
	Type      FlakeOutputType `json:"type"`
	Name      AttributeName   `json:"name"`
	Preset    Preset          `json:"preset"`
	MetaBuild *MetaBuild      `json:"meta_build,omitempty"`
	Logs      *logs.Logs      `json:"logs,omitempty"`
}

type MetaBuild struct {
	Closure string `json:"closure,omitempty"`
	// StoreURL is the supplied remote build store, or empty for a local build.
	StoreURL string `json:"-"`
	// SSHPolicy records the policy supplied to the build command, not the
	// behavior of a custom command that overrides it.
	SSHPolicy *NixSSHPolicy `json:"-"`
}

// NixSSHPolicy captures the composed global options and selected connection
// environment shared by the SSH stores in one stock copy.
type NixSSHPolicy struct {
	ConfigFile  string
	Options     string // canonical encoded NIX_SSHOPTS, in argv order
	Home        string
	SSHAuthSock string
}

// ClosureRef returns the full flake installable for evaluating or building the closure.
func (i *Installable) ClosureRef(flakeURL string) string {
	return flakeURL + "#" + ResolveFlakeInstallable(i.Type, i.Name, i.Preset)
}

// RemoteBuilder resolves the exact configured builder in the selected machine
// set, after SSH initialization. A nil builder with no error means a local build.
func (i *Installable) RemoteBuilder() (*machine.Machine, error) {
	if i.BuildOn == "" {
		return nil, nil //nolint:nilnil // An unset builder intentionally uses the local store.
	}

	builder, _ := i.Machines.Get(i.BuildOn)
	if builder == nil {
		return nil, errors.Errorf("%s: build_on %q must name a machine in this installable after filtering", i.Xpath, i.BuildOn)
	}

	if !builder.SSH.IsInitialized() || builder.SSH.IsLocal() {
		return nil, errors.Errorf("%s: build_on %q requires a non-local SSH connection", i.Xpath, i.BuildOn)
	}

	return builder, nil
}

// Init derives identity from the output type and name in the topology.
// The output type owns the entire preset.
func (i *Installable) Init(
	typeKey FlakeOutputType,
	nameKey string,
	parent *attributes.Attributes,
	customPresets CustomOutputTypes,
) {
	i.Type = typeKey
	i.Name = AttributeName(nameKey)
	i.Attributes.Init(nameKey, parent, typeKey.String())

	i.Preset = typeKey.ResolvePreset(customPresets)
	i.Logs = logs.New()
}
