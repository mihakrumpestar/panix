package machine

import (
	"fmt"
	"os"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/mihakrumpestar/panix/pkg/jsonerror"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/pkg/errors"
)

type SSHType string

const (
	SSHTypeBootstrap SSHType = "bootstrap"
	SSHTypeKexec     SSHType = "kexec"
	SSHTypeRegular   SSHType = "regular"
)

type Machine struct {
	attributes.Attributes

	SSH     ssh.SSHClient               `json:"ssh"`
	Tags    []string                    `json:"tags,omitempty"`
	Secrets []attributes.TransferSource `json:"secrets,omitempty"`

	SudoProgram       attributes.SudoProgram `json:"sudo_program,omitempty"`
	RsyncDefaultFlags []string               `json:"rsync_default_flags,omitempty"`
	RsyncCommand      []string               `json:"rsync_command,omitempty"`
	AutoRollback      bool                   `json:"auto_rollback,omitempty"`

	HardwareConfig  attributes.HardwareConfig  `json:"hardware_config"`
	ActivationHooks attributes.ActivationHooks `json:"activation_hooks"`
	Bootstrap       attributes.Bootstrap       `json:"bootstrap"`

	// Internal
	MetaInspect *atomicpointer.AtomicPointer[MetaInspect] `json:"meta_inspect,omitempty"` // Needs to be atomic (updates with executioner)
	Logs        *logs.Logs                                `json:"logs,omitempty"`
	// Needs to be atomic (updates from both workflow goroutines and UI).
	State *atomicpointer.AtomicPointer[State] `json:"machine_state,omitempty"`
}

type MetaInspect struct {
	Inspected      bool `json:"inspected,omitempty"`
	Reachable      bool `json:"reachable,omitempty"`
	SSHConnectable bool `json:"ssh_connectable,omitempty"`
	// Probed during the last RefreshSuperuser on the then-active SSH
	// connection; not re-probed after kexec switches the active connection.
	IsRoot bool `json:"is_root,omitempty"`
	// A real probe has run (vs. a dry-run placeholder), so a later dry-run
	// re-probe does not clobber the real value.
	IsRootProbed  bool `json:"is_root_probed,omitempty"`
	Bootstrapped  bool `json:"bootstrapped,omitempty"`
	RequiresKexec bool `json:"requires_kexec,omitempty"`
	NixAvailable  bool `json:"nix_available,omitempty"`

	OS           stringbyte.StringByte `json:"os,omitempty"`
	Architecture stringbyte.StringByte `json:"architecture,omitempty"`
	Generations  *Generations          `json:"generations,omitempty"`
	Date         stringbyte.StringByte `json:"date,omitempty"`
	OSVersion    stringbyte.StringByte `json:"nixos,omitempty"`
	Kernel       stringbyte.StringByte `json:"kernel,omitempty"`
}

type State struct {
	Status    stats.StatsState      `json:"status"`
	StatusMsg stringbyte.StringByte `json:"status_msg"`
	Phase     phase.Phase           `json:"phase"`
	Error     *jsonerror.JSONError  `json:"error,omitempty"`
	ActiveSSH SSHType               `json:"active_ssh,omitempty"`
}

type Generations struct {
	Current   uint   `json:"current"`
	Available []uint `json:"available"`
}

func (m *Machine) PostUnmarshalInit() {
	m.RebuildPhaseXpaths()

	if m.Logs == nil {
		m.Logs = logs.New()
	} else {
		m.Logs.PostUnmarshalInit()
	}

	if m.State == nil {
		m.State = atomicpointer.New[State]()
	}
}

func (m *Machine) Init(name string, parent *attributes.Attributes) {
	m.Attributes.Init(name, parent)

	m.MetaInspect = atomicpointer.New[MetaInspect]()
	m.State = atomicpointer.New[State]()

	m.Logs = logs.New()
}

// InitSSH runs after Init, only for selected machines.
func (m *Machine) InitSSH(localMachineHostname string, nixInfo nixver.Info) error {
	err := m.SSH.Init(m.Name.String(), localMachineHostname, nixInfo)
	if err != nil {
		return errors.Wrapf(err, "%s: failed to initialize machine SSH", m.Xpath)
	}

	if m.Bootstrap.SSH.IsInitialized() {
		err = m.Bootstrap.SSH.Init(m.Name.String(), localMachineHostname, nixInfo)
		if err != nil {
			return errors.Wrapf(err, "%s: failed to initialize bootstrap SSH", m.Xpath)
		}
	}

	return nil
}

func (m *Machine) GetActiveSSH() ssh.SSHClient {
	var sshClient ssh.SSHClient

	state := m.State.Load()

	activeSSH := state.ActiveSSH
	if activeSSH == "" {
		activeSSH = SSHTypeRegular
	}

	switch activeSSH {
	case SSHTypeRegular:
		sshClient = m.SSH
	case SSHTypeBootstrap:
		sshClient = m.Bootstrap.SSH
	case SSHTypeKexec:
		sshClient = m.SSH
		if m.Bootstrap.SSH.IsInitialized() {
			sshClient = m.Bootstrap.SSH
		}

		sshClient.Port = m.Bootstrap.Kexec.SSHPort.Get()
	}

	if !sshClient.IsInitialized() {
		panic("internal error: set active sshClient to nil")
	}

	return sshClient
}

// MaybeSudo returns the elevation prefix for SSH-user commands: the sudo
// program unless the user is root (rootness is known only at runtime).
func (m *Machine) MaybeSudo() []string {
	mi := m.MetaInspect.Load()
	if mi != nil && mi.IsRoot {
		return []string{}
	}

	return []string{m.SudoProgram.String()}
}

// MaybeSudoFor is MaybeSudo extended to a target user, and the single predicate
// behind every elevation decision: "" delegates to the SSH user, "root" needs
// no elevation, anything else gets the sudo program. Target-user rootness is
// name-based (su -l and the config speak usernames; a UID-0 alias under another
// name merely gets a redundant, fail-safe prefix), unlike the SSH user's UID probe.
func (m *Machine) MaybeSudoFor(user string) []string {
	if user == "" {
		return m.MaybeSudo()
	}

	if user == "root" {
		return []string{}
	}

	return []string{m.SudoProgram.String()}
}

// NixOSBootstrappingInProgress reports whether a NixOS bootstrap is in
// progress on this machine: the output type bootstraps NixOS
// (Preset.BootstrapsNixOS) and the final system is not installed yet, so the
// target is still the installer whose /mnt holds the future root. Unknown
// state (nothing stored in MetaInspect) counts as not yet installed. This is
// the single predicate behind every /mnt redirect: the nix copy store redirect
// and transfers targeting the bootstrapping root.
func (m *Machine) NixOSBootstrappingInProgress(bootstrapsNixOS bool) bool {
	if !bootstrapsNixOS {
		return false
	}

	metaInspect := m.MetaInspect.Load()

	return metaInspect == nil || !metaInspect.Bootstrapped
}

// MaybeBootstrappingPath prefixes restOfPath with the bootstrapping root while
// a NixOS bootstrap is in progress (NixOSBootstrappingInProgress). Pass
// Preset.BootstrapsNixOS() as bootstrapsNixOS: only the NixOS bootstrap
// installs to /mnt, the other bootstrap modes and unbootstrappable output
// types write to the live root.
func (m *Machine) MaybeBootstrappingPath(restOfPath string, bootstrapsNixOS bool) string {
	if m.NixOSBootstrappingInProgress(bootstrapsNixOS) {
		return "/mnt" + restOfPath
	}

	return restOfPath
}

func (m *Machine) ValidateSecretsPaths() error {
	var errs []string

	for _, secret := range m.Secrets {
		// Command-only sources have no local path to stat.
		if secret.LocalPath == "" {
			continue
		}

		_, err := os.Stat(secret.LocalPath)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: secrets local path does not exist: %s", m.Xpath, secret.LocalPath))
		}
	}

	if len(errs) == 0 {
		return nil
	}

	return errors.New(strings.Join(errs, "\n"))
}

func (m *Machine) ValidateBootstrapSecretsPaths() error {
	var errs []string

	for _, key := range m.Bootstrap.DiskEncryptionKeys {
		// Command-only sources have no local path to stat.
		if key.LocalPath == "" {
			continue
		}

		_, err := os.Stat(key.LocalPath)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: bootstrap disk encryption key local path does not exist: %s", m.Xpath, key.LocalPath))
		}
	}

	if len(errs) == 0 {
		return nil
	}

	return errors.New(strings.Join(errs, "\n"))
}
