package attributes

import (
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// Attributes holds the identity derived from the topology, not deployment policy.
type Attributes struct {
	Name  stringbyte.StringByte `json:"name,omitempty"`
	Xpath xpath.Xpath           `json:"xpath,omitzero"`

	// PhaseXpaths is pre-computed once during Init so the TUI render loop
	// avoids per-frame string concatenation.
	PhaseXpaths map[phase.Phase]xpath.Xpath `json:"-"`
}

// Init derives the path from the topology. An installable supplies its output
// type as a qualifier before its name.
func (a *Attributes) Init(name string, parent *Attributes, qualifiers ...string) {
	*a = Attributes{}
	a.FillMissingIdentity(name, parent, qualifiers...)
	a.RebuildPhaseXpaths()
}

// FillMissingIdentity uses topology keys, not recorded display names, for missing paths.
// Call before rebuilding the phase paths.
func (a *Attributes) FillMissingIdentity(key string, parent *Attributes, qualifiers ...string) {
	if a.Name == "" {
		a.Name = stringbyte.StringByte(key)
	}

	if a.Xpath.String() != "" {
		return
	}

	if parent != nil {
		a.Xpath = parent.Xpath
	}

	for _, qualifier := range qualifiers {
		a.addPathPart(qualifier)
	}

	a.addPathPart(key)
}

// RebuildPhaseXpaths also works on a snapshot's deserialized path.
func (a *Attributes) RebuildPhaseXpaths() {
	phases := phase.PhasesInOrder()
	a.PhaseXpaths = make(map[phase.Phase]xpath.Xpath, len(phases))

	for _, p := range phases {
		a.PhaseXpaths[p] = a.Xpath.NewXpathWithAppend(p.String())
	}
}

func (a *Attributes) addPathPart(part string) {
	if part != "" {
		a.Xpath = a.Xpath.NewXpathWithAppend(part)
	}
}

type TransferSource struct {
	LocalPath   string   `json:"localPath,omitempty"`
	Command     string   `json:"command,omitempty"`
	RemotePath  string   `json:"remotePath"`
	UID         *uint    `json:"uid,omitzero"`
	GID         *uint    `json:"gid,omitzero"`
	Permissions FileMode `json:"permissions,omitzero"`
}

type Bootstrap struct {
	SSH                           ssh.SSHClient    `json:"ssh"`
	DiskEncryptionKeys            []TransferSource `json:"diskEncryptionKeys,omitempty"`
	PostBootstrapHooks            []HookCommand    `json:"postBootstrapHooks,omitempty"`
	PostBootstrapInstallHooks     []HookCommand    `json:"postBootstrapInstallHooks,omitempty"`
	PostBootstrapProvisionedHooks []HookCommand    `json:"postBootstrapProvisionedHooks,omitempty"`
	Kexec                         KexecConfig      `json:"kexec"`
	Nix                           NixConfig        `json:"nix"`
	DisableNixInstall             bool             `json:"disableNixInstall,omitzero"`
	DisableDisko                  bool             `json:"disableDisko,omitzero"`
	DisableAutomaticReboot        bool             `json:"disableAutomaticReboot,omitzero"`
	ForceBootstrap                bool             `json:"forceBootstrap,omitzero"`
	ForceBootstrapKexec           bool             `json:"forceBootstrapKexec,omitzero"`
	AllowDestructiveActions       bool             `json:"allowDestructiveActions,omitzero"`
}

type NixConfig struct {
	URL              string   `json:"url,omitempty"`
	Args             []string `json:"args,omitzero"`
	CurlDefaultFlags []string `json:"curlDefaultFlags,omitzero"`
	CurlCommand      []string `json:"curlCommand,omitempty"`
}

const defaultNixInstallerURL = "https://install.determinate.systems/nix"

// GetURL returns the configured installer URL or the built-in one.
func (n NixConfig) GetURL() string {
	if n.URL != "" {
		return n.URL
	}

	return defaultNixInstallerURL
}

type KexecConfig struct {
	Image            KexecImage   `json:"image,omitempty"`
	ExtraFlags       []string     `json:"extraFlags,omitempty"`
	SSHPort          KexecSSHPort `json:"sshPort,omitzero"`
	CurlDefaultFlags []string     `json:"curlDefaultFlags,omitzero"`
	CurlCommand      []string     `json:"curlCommand,omitempty"`
	TarCommand       []string     `json:"tarCommand,omitempty"`
}

// HardwareConfig configures hardware config generation: the generator runs on the
// target and its output is written to Path on the machine running panix.
type HardwareConfig struct {
	Path     string    `json:"path,omitempty"`
	Generate Generator `json:"generate"`
}

// Generator pairs a generator's command prefix with the flags it needs: a
// replacement tool and its arguments are configured in one place.
type Generator struct {
	Command []string `json:"command,omitempty"`
	Args    []string `json:"args,omitzero"`
}

// HookCommand is one hook entry, shared by bootstrap and activation hooks: a
// plain sh -c shell program, or one of the reserved keywords
// HookWaitForOnline/HookWaitForOffline (exact match, not shell commands).
type HookCommand string

const HookWaitForOnline HookCommand = "waitForOnline"
const HookWaitForOffline HookCommand = "waitForOffline"

// ActivationHooks holds the machine's hooks wrapping the activation step.
type ActivationHooks struct {
	Pre  []HookCommand `json:"pre,omitempty"`
	Post []HookCommand `json:"post,omitempty"`
}
