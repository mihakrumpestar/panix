package attributes

import (
	"slices"

	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/mihakrumpestar/panix/pkg/structdefault"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// Attributes holds the identity derived from the topology, not deployment policy.
type Attributes struct {
	Name         stringbyte.StringByte `json:"name,omitempty"`
	Xpath        xpath.Xpath           `json:"xpath,omitzero"`
	ImplicitTags []string              `json:"-"`

	// PhaseXpaths is pre-computed once during Init so the TUI render loop
	// avoids per-frame string concatenation.
	PhaseXpaths map[phase.Phase]xpath.Xpath `json:"-"`
}

// Init derives the path and implicit selectors from the topology. An
// installable supplies its output type as a qualifier before its name.
func (a *Attributes) Init(name string, parent *Attributes, qualifiers ...string) {
	a.Name = stringbyte.StringByte(name)
	a.Xpath = xpath.Xpath{}
	a.ImplicitTags = nil

	if parent != nil {
		a.Xpath = parent.Xpath
		a.ImplicitTags = slices.Clone(parent.ImplicitTags)
	}

	for _, qualifier := range qualifiers {
		a.addIdentityPart(qualifier)
	}

	a.addIdentityPart(name)
	a.RebuildPhaseXpaths()
}

// RebuildPhaseXpaths also works on a snapshot's deserialized path.
func (a *Attributes) RebuildPhaseXpaths() {
	a.PhaseXpaths = make(map[phase.Phase]xpath.Xpath, len(phase.PhaseRegistry))

	for _, pm := range phase.PhaseRegistry {
		a.PhaseXpaths[pm.Phase] = a.Xpath.NewXpathWithAppend(pm.Phase.String())
	}
}

func (a *Attributes) addIdentityPart(part string) {
	if part != "" {
		a.Xpath = a.Xpath.NewXpathWithAppend(part)
		a.ImplicitTags = append(a.ImplicitTags, part)
	}
}

//nolint:lll
type TransferSource struct {
	LocalPath   string   `json:"local_path,omitempty" desc:"Path to a local file or dir. At least one of local_path or command is required, when both are set the command receives the path as PANIX_SECRET_LOCAL_PATH" validate:"required_without=Command"`
	Command     string   `json:"command,omitempty" desc:"Command whose stdout is streamed to remote_path. At least one of local_path or command is required, when both are set the command receives the path as PANIX_SECRET_LOCAL_PATH" validate:"required_without=LocalPath"`
	RemotePath  string   `json:"remote_path" desc:"Absolute path on remote machine" validate:"required,abspath"`
	UID         *uint    `json:"uid,omitempty" desc:"Optional User ID for remote" validate:"required_with=GID"`
	GID         *uint    `json:"gid,omitempty" desc:"Optional Group ID for remote" validate:"required_with=UID"`
	Permissions FileMode `json:"permissions,omitempty" desc:"File permissions" default:"0700" validate:"max=4095"`
}

//nolint:lll
type Bootstrap struct {
	SSH                           ssh.SSHClient    `json:"ssh" desc:"Bootstrap SSH configuration (used during initial provisioning)"`
	DiskEncryptionKeys            []TransferSource `json:"disk_encryption_keys,omitempty" desc:"Keys are transferred to root dir on remote, which is the installer. If you want them to be transferred to disk of the final system, prefix path with '/mnt'" validate:"dive"`
	PostBootstrapHooks            []HookCommand    `json:"post_bootstrap_hooks,omitempty" desc:"Commands to run after disko partitioning (NixOS bootstrap) or after the Nix installer (Nix installer bootstrap)"`
	PostBootstrapInstallHooks     []HookCommand    `json:"post_bootstrap_install_hooks,omitempty" desc:"Commands to run after nixos-install (before reboot)"`
	PostBootstrapProvisionedHooks []HookCommand    `json:"post_bootstrap_provisioned_hooks,omitempty" desc:"Commands to run after reboot (uses regular SSH)"`
	Kexec                         KexecConfig      `json:"kexec" desc:"Kexec configuration for bootstrapping non-NixOS machines or reinstalling a live NixOS installation"`
	Nix                           NixConfig        `json:"nix" desc:"Nix installer configuration used when the target lacks Nix"`
	DisableNixInstall             bool             `json:"disable_nix_install,omitempty" desc:"Skip installing Nix on targets that lack it" default:"false"`
	DisableDisko                  bool             `json:"disable_disko,omitempty" desc:"Disables building, transfer and execution of disko tool"`
	DisableAutomaticReboot        bool             `json:"disable_automatic_reboot,omitempty" desc:"Disable automatic reboot after nixos-install (useful for manual inspection or custom reboot handling)"`
	ForceBootstrap                bool             `json:"force_bootstrap,omitempty" desc:"Force bootstrap even if machine is already NixOS (requires allow_destructive_actions)" validate:"required_if=ForceBootstrapKexec true"`
	ForceBootstrapKexec           bool             `json:"force_bootstrap_kexec,omitempty" desc:"Force kexec method even if already in NixOS installer (requires force_bootstrap and allow_destructive_actions)"`
	AllowDestructiveActions       bool             `json:"allow_destructive_actions,omitempty" desc:"Allow destructive bootstrap actions (required for force_bootstrap and force_bootstrap_kexec)" validate:"required_if=ForceBootstrap true,required_if=ForceBootstrapKexec true"`
}

//nolint:lll
type NixConfig struct {
	URL              string   `json:"url,omitempty" desc:"Installer used to install Nix when the target lacks it (a shell script or an installer binary, e.g. the nix-installer release binary), as an https URL or a local path" validate:"omitempty,url_or_file" default:"https://install.determinate.systems/nix"`
	Args             []string `json:"args,omitempty" desc:"Arguments passed to the installer after the installer path, set to [] to pass none" default:"[install, --no-confirm]"`
	CurlDefaultFlags []string `json:"curl_default_flags,omitempty" desc:"List of base flags for curl, set to [] to pass none" default:"[--fail, -#, -L]"`
	CurlCommand      []string `json:"curl_command,omitempty" desc:"Command prefix for downloading the Nix installer" validate:"nonempty,dive,required" default:"[curl]"`
}

// GetURL returns the configured installer URL, or the built-in one from the
// field's default tag.
func (n NixConfig) GetURL() string {
	if n.URL != "" {
		return n.URL
	}

	return structdefault.String[NixConfig]("URL")
}

//nolint:lll
type KexecConfig struct {
	Image            KexecImage   `json:"image,omitempty" desc:"https URL or local path to kexec tarball for bootstrapping non-NixOS machines" validate:"omitempty,url_or_file" default:"https://github.com/nix-community/nixos-images/releases/latest/download/nixos-kexec-installer-noninteractive-$PANIX_ARCH-linux.tar.gz"`
	ExtraFlags       []string     `json:"extra_flags,omitempty" desc:"Extra flags to pass to kexec (e.g. '--no-sync')"`
	SSHPort          KexecSSHPort `json:"ssh_port,omitempty" desc:"SSH port for kexec installer" default:"22"`
	CurlDefaultFlags []string     `json:"curl_default_flags,omitempty" desc:"List of base flags for curl, set to [] to pass none" default:"[--fail, -#, -L]"`
	CurlCommand      []string     `json:"curl_command,omitempty" desc:"Command prefix for downloading the kexec tarball" validate:"nonempty,dive,required" default:"[curl]"`
	TarCommand       []string     `json:"tar_command,omitempty" desc:"Command prefix for extracting the kexec tarball" validate:"nonempty,dive,required" default:"[tar]"`
}

// HardwareConfig configures hardware config generation: the generator runs on the
// target and its output is written to Path on the machine running panix.
//
//nolint:lll
type HardwareConfig struct {
	Path     string    `json:"path,omitempty" desc:"Local path for the target's generated hardware config, written once the target runs the NixOS installer. Keep it inside your flake"`
	Generate Generator `json:"generate" desc:"Command and flags that generate the hardware config on the target"`
}

// Generator pairs a generator's command prefix with the flags it needs: a
// replacement tool and its arguments are configured in one place.
//
//nolint:lll
type Generator struct {
	Command []string `json:"command,omitempty" desc:"Command prefix for generating the hardware config on the target, e.g. [nixos-facter]" validate:"nonempty,dive,required" default:"[nixos-generate-config]"`
	Args    []string `json:"args,omitempty" desc:"Arguments passed to the generator, set to [] for a tool that takes none" default:"[--show-hardware-config, --no-filesystems]"`
}

// HookCommand is one hook entry, shared by bootstrap and activation hooks: a
// plain sh -c shell program, or one of the reserved keywords
// HookWaitForOnline/HookWaitForOffline (exact match, not shell commands).
type HookCommand string

const HookWaitForOnline HookCommand = "waitForOnline"
const HookWaitForOffline HookCommand = "waitForOffline"

// ActivationHooks holds the machine's hooks wrapping the activation step.
//
//nolint:lll
type ActivationHooks struct {
	Pre  []HookCommand `json:"pre,omitempty" desc:"Commands to run before activation (same format as bootstrap hooks); a failure skips activation and fails the machine without rollback, the system is untouched"`
	Post []HookCommand `json:"post,omitempty" desc:"Commands to run after activation succeeds, only for mutating modes (skipped for non-mutating modes such as dry-activate); a failure fails the deploy without rolling back the successful activation"`
}
