package ssh

import (
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"

	"github.com/mihakrumpestar/panix/pkg/nixver"
)

const (
	SSHDefaultUsername = "root"
	SSHDefaultPort     = 22
	NixSSHOptsEnv      = "NIX_SSHOPTS"

	controlSocketDirPerm os.FileMode = 0o700
)

//nolint:lll,recvcheck
type SSHClient struct {
	// Machine key is ssh alias if hostname is not set
	Hostname                 string         `json:"hostname,omitempty" desc:"SSH hostname or IP address" validate:"omitempty,hostname_rfc1123"`
	Port                     uint16         `json:"port,omitzero" desc:"SSH port number" default:"22" validate:"omitempty,port"`
	Username                 string         `json:"username,omitempty" desc:"SSH username" default:"root"`
	IdentityFile             string         `json:"identityFile,omitempty" validate:"omitempty,filepath" desc:"Path to SSH private key"`
	DisableStrictKeyChecking bool           `json:"disableStrictKeyChecking,omitzero" desc:"Disable strict host key checking (default: false)"`
	DisableAutoAddHostKey    bool           `json:"disableAutoAddHostKey,omitzero" desc:"Disable automatically adding host key to known_hosts on first connection (default: false)"`
	KnownHostsFile           KnownHostsFile `json:"knownHostsFile,omitempty" validate:"omitempty,filepath" desc:"Path to known_hosts file for SSH host key verification (default: user's ~/.ssh/known_hosts, bootstrap SSH uses a temporary file)"`
	ExtraFlags               []string       `json:"extraFlags,omitempty" desc:"Extra flags passed to ssh (e.g. '-o', 'StrictHostKeyChecking=yes')"`

	isLocal            bool
	hostnameIsAlias    bool
	alias              string
	configFile         string
	explicitConfigFile bool
	nixInfo            nixver.Info // runtime-detected nix implementation
}

func (sC *SSHClient) Init(machineName, localMachine string, nixInfo nixver.Info, nixSSHOpts string) error {
	sC.nixInfo = nixInfo

	var err error

	sC.IdentityFile, err = resolveIdentityFile(sC.IdentityFile)
	if err != nil {
		return err
	}

	sC.resolveHostname(machineName)

	// Determine if machine is local before accessing SSH config.
	// Local machines don't need SSH at all, so skip SSH config resolution.
	sC.isLocal = sC.Hostname == localMachine

	if !sC.isLocal {
		err = sC.selectConfigFile(nixSSHOpts)
		if err != nil {
			return err
		}
	}

	if sC.hostnameIsAlias && !sC.isLocal {
		resolveErr := getCachedSSHConfig(sC.configFile).RetrieveFullParamsFromSSHConfig(sC)
		if resolveErr != nil {
			log.Warn().Err(resolveErr).Str("alias", machineName).Msg("failed to resolve SSH alias from config")
		}
	}

	sC.applyDefaults()

	return nil
}

// ConfigFile identifies the SSH config selected at initialization. Empty
// means OpenSSH's usual files; "none" means no files.
func (sC SSHClient) ConfigFile() string {
	return sC.configFile
}

// NixExecutable is the startup client this connection's store URL and SSH
// options were rendered for.
func (sC SSHClient) NixExecutable() string {
	return sC.nixInfo.Executable()
}

func (sC SSHClient) IsInitialized() bool {
	return sC.Hostname != ""
}

// SSHTarget returns the hostname or alias to use as the SSH connection target.
// When the hostname is an SSH config alias, returns the alias (SSH config resolves it).
// Otherwise returns the resolved hostname (IP address).
func (sC SSHClient) SSHTarget() string {
	if sC.alias != "" {
		return sC.alias
	}

	return sC.Hostname
}

func (sC SSHClient) IsLocal() bool {
	return sC.isLocal
}

func (sC SSHClient) PortString() string {
	return strconv.Itoa(int(sC.Port))
}

func (sC SSHClient) HostPortString() string {
	return net.JoinHostPort(sC.Hostname, sC.PortString())
}

// MaybeSSHCommandArguments returns SSH CLI arguments for use by panix's executioner.
// The connection flags are separate from options used by Nix store URLs.
func (sC *SSHClient) MaybeSSHCommandArguments() []string {
	var sshArgs []string

	if !sC.hostnameIsAlias {
		sshArgs = append(sshArgs, "-l", sC.Username, "-p", sC.PortString())

		if sC.IdentityFile != "" {
			sshArgs = append(sshArgs, "-i", sC.IdentityFile)
		}
	}

	return sC.appendSSHOptions(sshArgs, nil, "")
}

// NixSSHOptions composes the value of NIX_SSHOPTS for a Panix-managed SSH
// store. Phase options may not change the config file, host name, user, or
// port used to identify a Panix-managed store.
func (sC SSHClient) NixSSHOptions(value string) (string, error) {
	args, options, err := sC.parseNixOptions(value)
	if err != nil {
		return "", err
	}

	if options.overridesEndpoint {
		return "", errors.New(NixSSHOptsEnv + " cannot set HostName, User or Port for a Panix-managed store; use SSH config or ssh connection fields")
	}

	if options.configFile != "" && options.configFile != sC.configFile && !sC.explicitConfigFile {
		return "", errors.New(NixSSHOptsEnv + " selects a different SSH config file; set -F in the process environment or nix.env for all phases")
	}

	result, err := joinNixSSHArgs(sC.appendSSHOptions(nil, args, options.configFile), sC.nixInfo)

	return result, errors.Wrap(err, "cannot encode "+NixSSHOptsEnv)
}

// NixStoreURL returns a nix store URL for this SSH client.
//
// When hostnameIsAlias=true, returns "ssh-ng://<alias>" (SSH config resolves everything else).
// When hostnameIsAlias=false, returns:
//   - Nix: "ssh-ng://user@hostname:port[?ssh-key=<path>]"
//   - Lix: "ssh-ng://user@hostname?port=number[&ssh-key=<path>]"
func (sC SSHClient) NixStoreURL() string {
	if sC.hostnameIsAlias {
		return "ssh-ng://" + sC.SSHTarget()
	}

	url := "ssh-ng://" + sC.Username + "@" + sC.Hostname

	if sC.nixInfo.GetFlavor() == nixver.FlavorLix {
		url += "?port=" + sC.PortString()
	} else {
		url += ":" + sC.PortString()
	}

	if sC.IdentityFile != "" {
		sep := "?"
		if sC.nixInfo.GetFlavor() == nixver.FlavorLix {
			sep = "&"
		}

		url += sep + "ssh-key=" + sC.IdentityFile
	}

	return url
}

// NixStoreURLWithParams returns NixStoreURL() with additional URL query parameters appended.
// Handles the correct separator (& vs ?) depending on whether the URL already has query params.
// e.g., NixStoreURLWithParams("remote-store=local", "root=/mnt").
func (sC SSHClient) NixStoreURLWithParams(params ...string) string {
	url := sC.NixStoreURL()

	var parts []string

	separator := "?"
	if strings.Contains(url, "?") {
		separator = "&"
	}

	for _, p := range params {
		parts = append(parts, separator+p)
		separator = "&"
	}

	return url + strings.Join(parts, "")
}

func (sC *SSHClient) selectConfigFile(nixSSHOpts string) error {
	machineOptions, err := scanSSHArgs(sC.ExtraFlags)
	if err != nil {
		return errors.Wrap(err, "invalid ssh.extraFlags")
	}

	if machineOptions.overridesEndpoint {
		return errors.New("ssh.extraFlags cannot set HostName, User or Port; use SSH config or ssh connection fields")
	}

	if machineOptions.configFile != "" {
		sC.configFile = machineOptions.configFile
		sC.explicitConfigFile = true

		return nil
	}

	_, nixOptions, err := sC.parseNixOptions(nixSSHOpts)
	if err != nil {
		return err
	}

	sC.configFile = nixOptions.configFile

	return nil
}

func (sC SSHClient) parseNixOptions(value string) ([]string, sshArgScan, error) {
	args, err := splitNixSSHArgs(value, sC.nixInfo)
	if err != nil {
		return nil, sshArgScan{}, errors.Wrap(err, "invalid "+NixSSHOptsEnv)
	}

	options, err := scanSSHArgs(args)

	return args, options, errors.Wrap(err, "invalid "+NixSSHOptsEnv)
}

func (sC SSHClient) appendSSHOptions(sshArgs, nixArgs []string, nixConfigFile string) []string {
	// Most OpenSSH options take their first value. Keep per-connection flags
	// and explicit host-key settings ahead of Nix options, but put defaults last.
	sshArgs = append(sshArgs, sC.ExtraFlags...)

	if !sC.hostnameIsAlias && sC.IdentityFile != "" {
		sshArgs = append(sshArgs, "-o", "IdentitiesOnly=yes")
	}

	sshArgs = append(sshArgs, sC.explicitHostKeyArgs()...)
	sshArgs = append(sshArgs, nixArgs...)

	// Unlike -o, -F takes its last value. Keep the selected file in effect.
	if sC.configFile != "" && !sC.configAlreadySelected(nixConfigFile) {
		sshArgs = append(sshArgs, "-F", sC.configFile)
	}

	// %C identifies the endpoint, not the config file or trust settings.
	// Leave multiplexing to user configuration when an alternate file or
	// additional Nix options could make the same endpoint a different connection.
	if sC.configFile == "" && len(nixArgs) == 0 {
		sshArgs = append(sshArgs, sC.controlMasterArgs()...)
	}

	if !sC.DisableStrictKeyChecking && !sC.DisableAutoAddHostKey {
		sshArgs = append(sshArgs, "-o", "StrictHostKeyChecking=accept-new")
	}

	return sshArgs
}

func (sC SSHClient) configAlreadySelected(nixConfigFile string) bool {
	return nixConfigFile == sC.configFile || (nixConfigFile == "" && sC.explicitConfigFile)
}

// resolveHostname sets the hostname from machineName. If all minimal SSH config fields are
// unset (indicating SSH config alias usage), machineName becomes the alias and hostnameIsAlias
// is set. Otherwise, machineName is used as the hostname directly.
func (sC *SSHClient) resolveHostname(machineName string) {
	if sC.Hostname == "" && sC.Port == 0 && sC.Username == "" && sC.IdentityFile == "" {
		sC.Hostname = machineName
		sC.hostnameIsAlias = true
		sC.alias = machineName
	} else if sC.Hostname == "" {
		sC.Hostname = machineName
	}
}

// applyDefaults sets default values for username and port if not explicitly configured.
func (sC *SSHClient) applyDefaults() {
	if sC.Username == "" && sC.hostnameIsAlias && !sC.isLocal {
		// With no User directive, OpenSSH logs in as the local account.
		account, err := user.Current()
		if err == nil {
			sC.Username = account.Username
		}
	}

	if sC.Username == "" {
		sC.Username = SSHDefaultUsername
	}

	if sC.Port == 0 {
		sC.Port = SSHDefaultPort
	}
}

// explicitHostKeyArgs returns the per-connection host-key policy apart from
// the default accept-new behavior.
func (sC SSHClient) explicitHostKeyArgs() []string {
	if sC.DisableStrictKeyChecking {
		return []string{"-o", "UserKnownHostsFile=/dev/null", "-o", "StrictHostKeyChecking=no"}
	}

	if sC.KnownHostsFile != "" {
		return []string{"-o", "UserKnownHostsFile=" + string(sC.KnownHostsFile)}
	}

	return nil
}

// fallbackControlSocketDir is created lazily once per process so every SSH
// invocation shares the same private directory and can reuse ControlMaster
// sessions.
var fallbackControlSocketDir = sync.OnceValues(createFallbackControlSocketDir) //nolint:gochecknoglobals // process-wide fallback directory

func createFallbackControlSocketDir() (string, error) {
	dir, err := os.MkdirTemp("", "panix-ssh-")
	if err != nil {
		return "", errors.Wrap(err, "failed to create fallback SSH control socket directory")
	}

	return dir, nil
}

// controlMasterArgs returns SSH arguments for connection multiplexing.
// Benchmarked: ~150ms without → ~11ms with per command on a QEMU VM.
// ControlMaster is disabled when no private control socket directory can be
// secured.
func (sC SSHClient) controlMasterArgs() []string {
	socketPath, ok := sC.controlSocketPath()
	if !ok {
		return nil
	}

	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + socketPath,
		"-o", "ControlPersist=60",
	}
}

// controlSocketPath returns the SSH control socket path and whether
// ControlMaster can safely be used. It lives in a private per-user directory
// and uses OpenSSH's %C token so the connection hash covers the local host,
// remote host, user, and port. This prevents two users on the same host/port
// from sharing one authenticated master session.
//
// When the per-user directory cannot be verified as private, a fresh private
// temporary directory is used. If that also fails, ControlMaster is disabled
// rather than using an insecure path.
func (sC SSHClient) controlSocketPath() (string, bool) {
	dir := controlSocketDir()
	if dir != "" {
		err := ensurePrivateControlDir(dir)
		if err == nil {
			return filepath.Join(dir, "%C"), true
		}

		log.Warn().Err(err).Str("dir", dir).
			Msg("failed to secure per-user SSH control socket directory, using a private temporary directory")
	}

	fallbackDir, fallbackErr := fallbackControlSocketDir()
	if fallbackErr != nil {
		log.Warn().Err(fallbackErr).Msg("failed to create fallback SSH control socket directory, disabling ControlMaster")

		return "", false
	}

	return filepath.Join(fallbackDir, "%C"), true
}

// ensurePrivateControlDir creates dir if needed and verifies that it is a real
// directory owned by the current user with mode 0700.
func ensurePrivateControlDir(dir string) error {
	err := os.MkdirAll(dir, controlSocketDirPerm)
	if err != nil {
		return errors.Wrap(err, "failed to create SSH control socket directory")
	}

	needsChmod, err := inspectPrivateControlDir(dir)
	if err != nil {
		return err
	}

	if !needsChmod {
		return nil
	}

	// MkdirAll honours the umask and does not fix pre-existing modes.
	// #nosec G302 -- the owner needs execute permission to traverse this private directory.
	chmodErr := os.Chmod(dir, controlSocketDirPerm)
	if chmodErr != nil {
		return errors.Wrap(chmodErr, "failed to secure SSH control socket directory")
	}

	needsChmod, err = inspectPrivateControlDir(dir)
	if err != nil {
		return err
	}

	if needsChmod {
		return errors.Errorf("SSH control socket directory %q could not be secured", dir)
	}

	return nil
}

// inspectPrivateControlDir verifies that dir is a real directory owned by the
// current user. It reports whether the mode still needs to be tightened.
func inspectPrivateControlDir(dir string) (bool, error) {
	// Lstat rejects a symlinked directory instead of following it.
	info, err := os.Lstat(dir)
	if err != nil {
		return false, errors.Wrap(err, "failed to inspect SSH control socket directory")
	}

	if !info.IsDir() {
		return false, errors.Errorf("SSH control socket path %q is not a real directory", dir)
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return false, errors.Errorf("SSH control socket directory %q is not owned by the current user", dir)
	}

	return info.Mode().Perm() != controlSocketDirPerm, nil
}

// controlSocketDir returns panix's private per-user directory for SSH control
// sockets. It deliberately avoids the shared temp directory.
func controlSocketDir() string {
	dir, err := os.UserCacheDir()
	if err == nil && dir != "" {
		return filepath.Join(dir, "panix", "ssh")
	}

	dir, err = os.UserHomeDir()
	if err == nil && dir != "" {
		return filepath.Join(dir, ".cache", "panix", "ssh")
	}

	// Never fall back to a shared or working directory: the caller uses a
	// private temporary directory instead.
	return ""
}

func resolveIdentityFile(path string) (string, error) {
	if path == "" {
		return path, nil
	}

	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.Wrap(err, "failed to resolve home directory for identity file")
		}

		path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errors.Wrap(err, "failed to resolve absolute path for identity file")
	}

	return abs, nil
}
