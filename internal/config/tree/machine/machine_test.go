package machine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// --- Helpers ---

// newTestMachine seeds State and MetaInspect; callers set the fields under test.
func newTestMachine() *Machine {
	return &Machine{
		State:       atomicpointer.New[State](),
		MetaInspect: atomicpointer.New[MetaInspect](),
	}
}

// --- GetActiveSSH: SSHTypeRegular ---

func TestGetActiveSSH_Regular(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.1",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/id_ed25519",
	}
	mach.State.Store(&State{ActiveSSH: SSHTypeRegular})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.1", result.Hostname)
	assertion.Equal(uint16(22), result.Port)
	assertion.Equal("root", result.Username)
	assertion.Equal("/home/user/.ssh/id_ed25519", result.IdentityFile)
}

func TestGetActiveSSH_EmptyActiveSSH_DefaultsToRegular(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{Hostname: "10.0.0.1", Port: 22, Username: "root"}
	// ActiveSSH is "" (zero value of SSHType) and should default to SSHTypeRegular
	mach.State.Store(&State{})

	result := mach.GetActiveSSH()

	assert.Equal(t, "10.0.0.1", result.Hostname)
}

// --- GetActiveSSH: SSHTypeBootstrap ---

func TestGetActiveSSH_Bootstrap(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Bootstrap.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.2",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/bootstrap_key",
	}
	mach.State.Store(&State{ActiveSSH: SSHTypeBootstrap})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.2", result.Hostname)
	assertion.Equal(uint16(22), result.Port)
	assertion.Equal("root", result.Username)
	assertion.Equal("/home/user/.ssh/bootstrap_key", result.IdentityFile)
}

// --- GetActiveSSH: SSHTypeKexec ---
//
// The kexec reconnect path derives its port from KexecConfig.SSHPort; the zero
// value must resolve to ssh.SSHDefaultPort (22), or panix cannot reconnect
// after kexec boot.

func TestGetActiveSSH_Kexec_DefaultSSHPort(t *testing.T) {
	t.Parallel()

	// Raw zero would dial hostname:0, which always fails.
	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{Hostname: "10.0.0.3", Port: 22222, Username: "root"}
	mach.Bootstrap.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.3",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/bootstrap_key",
	}
	mach.Bootstrap.Kexec.SSHPort = 0 // not set in config
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.3", result.Hostname, "hostname should come from bootstrap SSH")
	assertion.Equal(uint16(22), result.Port, "port must default to 22 when SSHPort is zero")
	assertion.Equal("root", result.Username)
	assertion.Equal("/home/user/.ssh/bootstrap_key", result.IdentityFile)
}

func TestGetActiveSSH_Kexec_CustomSSHPort(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{Hostname: "10.0.0.3", Port: 22222, Username: "root"}
	mach.Bootstrap.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.3",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/bootstrap_key",
	}
	mach.Bootstrap.Kexec.SSHPort = 22222
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.3", result.Hostname)
	assertion.Equal(uint16(22222), result.Port, "port should be overridden to custom SSHPort")
	assertion.Equal("root", result.Username)
	assertion.Equal("/home/user/.ssh/bootstrap_key", result.IdentityFile)
}

func TestGetActiveSSH_Kexec_BootstrapSSHNotInitialized_DefaultPort(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.4",
		Port:         22222,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/regular_key",
	}
	// Bootstrap SSH hostname is empty → IsInitialized() returns false
	mach.Bootstrap.Kexec.SSHPort = 0
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.4", result.Hostname, "hostname should come from regular SSH when bootstrap SSH is not initialized")
	assertion.Equal(uint16(22), result.Port, "port should default to 22 when SSHPort is zero")
	assertion.Equal("root", result.Username)
	assertion.Equal("/home/user/.ssh/regular_key", result.IdentityFile)
}

func TestGetActiveSSH_Kexec_BootstrapSSHNotInitialized_CustomPort(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.4",
		Port:         22222,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/regular_key",
	}
	mach.Bootstrap.Kexec.SSHPort = 2222
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("10.0.0.4", result.Hostname)
	assertion.Equal(uint16(2222), result.Port)
	assertion.Equal("/home/user/.ssh/regular_key", result.IdentityFile)
}

func TestGetActiveSSH_Kexec_BootstrapSSHTakesPrecedenceOverRegular(t *testing.T) {
	t.Parallel()

	// Both SSH configs are initialized; Bootstrap.SSH wins.
	mach := newTestMachine()
	mach.SSH = ssh.SSHClient{
		Hostname: "regular-host",
		Port:     22222,
		Username: "regular-user",
	}
	mach.Bootstrap.SSH = ssh.SSHClient{
		Hostname:     "bootstrap-host",
		Port:         22,
		Username:     "bootstrap-user",
		IdentityFile: "/bootstrap_key",
	}
	mach.Bootstrap.Kexec.SSHPort = 22
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()

	assertion := assert.New(t)
	assertion.Equal("bootstrap-host", result.Hostname, "bootstrap SSH should take precedence")
	assertion.Equal(uint16(22), result.Port, "port should be overridden by SSHPort")
	assertion.Equal("bootstrap-user", result.Username)
	assertion.Equal("/bootstrap_key", result.IdentityFile)
}

func TestGetActiveSSH_Kexec_SSHPortScenarios(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		sshPort      attributes.KexecSSHPort
		expectedPort uint16
	}{
		{"zero value defaults to 22", 0, 22},
		{"explicit 22", 22, 22},
		{"custom 22222", 22222, 22222},
		{"custom 2222", 2222, 2222},
		{"custom 1", 1, 1},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			mach := newTestMachine()
			mach.SSH = ssh.SSHClient{Hostname: "10.0.0.5", Port: 22222, Username: "root"}
			mach.Bootstrap.SSH = ssh.SSHClient{
				Hostname:     "10.0.0.5",
				Port:         22,
				Username:     "root",
				IdentityFile: "/key",
			}
			mach.Bootstrap.Kexec.SSHPort = testCase.sshPort
			mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

			result := mach.GetActiveSSH()

			assertion := assert.New(t)
			assertion.Equal(testCase.expectedPort, result.Port)
			assertion.Equal("10.0.0.5", result.Hostname)
		})
	}
}

func TestGetActiveSSH_Kexec_DoesNotMutateOriginalSSHClient(t *testing.T) {
	t.Parallel()

	// GetActiveSSH must return a copy: mutating it must not affect the originals.
	mach := newTestMachine()
	mach.Bootstrap.SSH = ssh.SSHClient{
		Hostname:     "10.0.0.6",
		Port:         22,
		Username:     "root",
		IdentityFile: "/key",
	}
	mach.Bootstrap.Kexec.SSHPort = 22222
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	result := mach.GetActiveSSH()
	result.Port = 9999 // mutate the returned copy

	assert.Equal(t, uint16(22), mach.Bootstrap.SSH.Port, "original Bootstrap.SSH.Port must not be mutated")
}

// --- GetActiveSSH: Panic cases ---

func TestGetActiveSSH_PanicsWhenRegularSSHNotInitialized(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	// SSH hostname is empty → IsInitialized() returns false
	mach.State.Store(&State{ActiveSSH: SSHTypeRegular})

	assert.Panics(t, func() {
		mach.GetActiveSSH()
	})
}

func TestGetActiveSSH_PanicsWhenBootstrapSSHNotInitialized(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	// Bootstrap SSH hostname is empty → IsInitialized() returns false
	mach.State.Store(&State{ActiveSSH: SSHTypeBootstrap})

	assert.Panics(t, func() {
		mach.GetActiveSSH()
	})
}

func TestGetActiveSSH_PanicsWhenKexecAndNoSSHInitialized(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Bootstrap.Kexec.SSHPort = 22
	mach.State.Store(&State{ActiveSSH: SSHTypeKexec})

	assert.Panics(t, func() {
		mach.GetActiveSSH()
	})
}

// --- MaybeSudo ---

func TestMaybeSudo_IsRoot(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: true})

	result := mach.MaybeSudo()

	assert.Empty(t, result)
}

func TestMaybeSudo_NotRoot_DefaultSudo(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	result := mach.MaybeSudo()

	assert.Equal(t, []string{"sudo"}, result)
}

func TestMaybeSudo_CustomSudoProgram(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SudoProgram = attributes.SudoProgram("doas")
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	result := mach.MaybeSudo()

	assert.Equal(t, []string{"doas"}, result)
}

func TestMaybeSudo_IsRootIgnoresSudoProgram(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SudoProgram = attributes.SudoProgram("doas")
	mach.MetaInspect.Store(&MetaInspect{IsRoot: true})

	result := mach.MaybeSudo()

	assert.Empty(t, result, "when IsRoot, sudo program is not needed")
}

// --- MaybeSudoFor ---

func TestMaybeSudoFor_EmptyUserDelegatesToMaybeSudo(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	assert.Equal(t, mach.MaybeSudo(), mach.MaybeSudoFor(""))

	mach.MetaInspect.Store(&MetaInspect{IsRoot: true})
	assert.Equal(t, mach.MaybeSudo(), mach.MaybeSudoFor(""))
}

func TestMaybeSudoFor_NonRootUser(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	// Named target users need elevation even when the SSH user is root:
	// su -l drops privileges to run as that user.
	result := mach.MaybeSudoFor("alice")

	assert.Equal(t, []string{"sudo"}, result)
}

// Named-user elevation ignores IsRoot: su -l always drops privileges, so the
// sudo program is required regardless.
func TestMaybeSudoFor_NamedUserIsIndependentOfSSHRootness(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: true})

	result := mach.MaybeSudoFor("bob")

	assert.Equal(t, []string{"sudo"}, result)
}

// Unknown rootness (nothing stored in MetaInspect, e.g. before Machine.Init
// seeds it) must assume elevation is needed.
func TestMaybeSudo_NilMetaInspectFailsClosed(t *testing.T) {
	t.Parallel()

	mach := &Machine{MetaInspect: &atomicpointer.AtomicPointer[MetaInspect]{}}
	require.Nil(t, mach.MetaInspect.Load(), "precondition: nothing stored in the atomic")

	result := mach.MaybeSudo()

	assert.Equal(t, []string{"sudo"}, result)
}

func TestMaybeSudoFor_RootUserNeedsNoElevation(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.SudoProgram = attributes.SudoProgram("doas")
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	result := mach.MaybeSudoFor("root")

	assert.Empty(t, result, "root needs no elevation regardless of SSH user or sudo program")
}

// --- MaybeBootstrappingPath / NixOSBootstrappingInProgress ---

// maybeBootstrappingPathCase pins one redirect matrix row: the /mnt prefix
// applies only while a NixOS bootstrap is in progress (the preset bootstraps
// NixOS and the final system is not installed yet). BootstrapNixInstall and
// BootstrapNone targets write to the live root, their Nix availability never
// redirects.
type maybeBootstrappingPathCase struct {
	name            string
	bootstrapsNixOS bool
	metaInspect     *MetaInspect // nil leaves the state unknown
	path            string
	want            string
	wantInProgress  bool
}

var maybeBootstrappingPathCases = []maybeBootstrappingPathCase{
	{
		name:            "BootstrapsNixOS unbootstrapped: /mnt prefix",
		bootstrapsNixOS: true,
		metaInspect:     &MetaInspect{Bootstrapped: false},
		path:            "/etc/nixos",
		want:            "/mnt/etc/nixos",
		wantInProgress:  true,
	},
	{
		name:            "BootstrapsNixOS unbootstrapped with nix missing: /mnt prefix",
		bootstrapsNixOS: true,
		metaInspect:     &MetaInspect{Bootstrapped: false, NixAvailable: false},
		path:            "/etc/nixos",
		want:            "/mnt/etc/nixos",
		wantInProgress:  true,
	},
	{
		name:            "BootstrapsNixOS bootstrapped: plain path",
		bootstrapsNixOS: true,
		metaInspect:     &MetaInspect{Bootstrapped: true},
		path:            "/etc/nixos",
		want:            "/etc/nixos",
	},
	{
		name:            "BootstrapsNixOS unknown state: /mnt prefix (assume not installed)",
		bootstrapsNixOS: true,
		metaInspect:     nil,
		path:            "/etc/nixos",
		want:            "/mnt/etc/nixos",
		wantInProgress:  true,
	},
	{
		name:        "BootstrapNixInstall with nix missing: plain path",
		metaInspect: &MetaInspect{Bootstrapped: false, NixAvailable: false},
		path:        "/etc/nixos",
		want:        "/etc/nixos",
	},
	{
		name:        "BootstrapNixInstall with nix present: plain path",
		metaInspect: &MetaInspect{Bootstrapped: false, NixAvailable: true},
		path:        "/etc/nixos",
		want:        "/etc/nixos",
	},
	{
		name:        "BootstrapNone: plain path",
		metaInspect: &MetaInspect{NixAvailable: true},
		path:        "/etc/nixos",
		want:        "/etc/nixos",
	},
	{
		name:            "BootstrapsNixOS unbootstrapped empty path: bare /mnt",
		bootstrapsNixOS: true,
		metaInspect:     &MetaInspect{Bootstrapped: false},
		path:            "",
		want:            "/mnt",
		wantInProgress:  true,
	},
}

// The redirect must follow the single predicate shared with the nix copy
// store redirect (Machine.NixOSBootstrappingInProgress).
func TestMaybeBootstrappingPath_BootstrapModes(t *testing.T) {
	t.Parallel()

	for _, tt := range maybeBootstrappingPathCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newTestMachine()
			if tt.metaInspect != nil {
				mach.MetaInspect.Store(tt.metaInspect)
			}

			assert.Equal(t, tt.want, mach.MaybeBootstrappingPath(tt.path, tt.bootstrapsNixOS))
			assert.Equal(t, tt.wantInProgress, mach.NixOSBootstrappingInProgress(tt.bootstrapsNixOS))
		})
	}
}

// --- ValidateSecretsPaths ---

func TestValidateSecretsPaths_NoSecrets(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")

	err := mach.ValidateSecretsPaths()

	assert.NoError(t, err)
}

func TestValidateSecretsPaths_ExistingFile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	secretFile := filepath.Join(tmpDir, "secret.key")
	require.NoError(t, os.WriteFile(secretFile, []byte("secret"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: secretFile, RemotePath: "/etc/secret.key"},
	}

	err := mach.ValidateSecretsPaths()

	assert.NoError(t, err)
}

func TestValidateSecretsPaths_ExistingDirectory(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	secretDir := filepath.Join(tmpDir, "secrets")
	require.NoError(t, os.Mkdir(secretDir, 0700))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: secretDir, RemotePath: "/etc/secrets"},
	}

	err := mach.ValidateSecretsPaths()

	assert.NoError(t, err)
}

func TestValidateSecretsPaths_NonExistentFile(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: "/nonexistent/path/secret.key", RemotePath: "/etc/secret.key"},
	}

	err := mach.ValidateSecretsPaths()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "secrets local path does not exist")
	assert.Contains(t, err.Error(), "/nonexistent/path/secret.key")
}

func TestValidateSecretsPaths_MultipleSecrets_OneMissing(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	existingFile := filepath.Join(tmpDir, "existing.key")
	require.NoError(t, os.WriteFile(existingFile, []byte("key"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: existingFile, RemotePath: "/etc/existing.key"},
		{LocalPath: "/nonexistent/missing.key", RemotePath: "/etc/missing.key"},
	}

	err := mach.ValidateSecretsPaths()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing.key")
	assert.NotContains(t, err.Error(), "existing.key")
}

func TestValidateSecretsPaths_MultipleSecrets_AllExist(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	file1 := filepath.Join(tmpDir, "key1")
	file2 := filepath.Join(tmpDir, "key2")

	require.NoError(t, os.WriteFile(file1, []byte("1"), 0600))
	require.NoError(t, os.WriteFile(file2, []byte("2"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: file1, RemotePath: "/etc/key1"},
		{LocalPath: file2, RemotePath: "/etc/key2"},
	}

	err := mach.ValidateSecretsPaths()

	assert.NoError(t, err)
}

// Command-only sources produce their content at transfer time, so there is no
// local path to stat.
func TestValidateSecretsPaths_CommandOnlySkipped(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{Command: "vault kv get -field=password secret/app", RemotePath: "/etc/secret.key"},
	}

	assert.NoError(t, mach.ValidateSecretsPaths())
}

// A source with both a local path and a command still stats the local path,
// because it is exported to the command as PANIX_SECRET_LOCAL_PATH.
func TestValidateSecretsPaths_LocalPathAndCommand(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	secretFile := filepath.Join(tmpDir, "secret.key")
	require.NoError(t, os.WriteFile(secretFile, []byte("secret"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{LocalPath: secretFile, Command: "cat $PANIX_SECRET_LOCAL_PATH", RemotePath: "/etc/secret.key"},
	}

	assert.NoError(t, mach.ValidateSecretsPaths())
}

// Command-only sources are skipped without masking missing local paths of
// other secrets.
func TestValidateSecretsPaths_CommandOnlyDoesNotMaskMissingPath(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Secrets = []attributes.TransferSource{
		{Command: "echo secret", RemotePath: "/etc/command.key"},
		{LocalPath: "/nonexistent/path/secret.key", RemotePath: "/etc/secret.key"},
	}

	err := mach.ValidateSecretsPaths()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "/nonexistent/path/secret.key")
}

// --- ValidateBootstrapSecretsPaths ---

func TestValidateBootstrapSecretsPaths_NoKeys(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")

	err := mach.ValidateBootstrapSecretsPaths()

	assert.NoError(t, err)
}

func TestValidateBootstrapSecretsPaths_ExistingFile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	keyFile := filepath.Join(tmpDir, "disk-encryption.key")
	require.NoError(t, os.WriteFile(keyFile, []byte("key"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{LocalPath: keyFile, RemotePath: "/tmp/disk-encryption.key"},
	}

	err := mach.ValidateBootstrapSecretsPaths()

	assert.NoError(t, err)
}

func TestValidateBootstrapSecretsPaths_NonExistentFile(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{LocalPath: "/nonexistent/disk-encryption.key", RemotePath: "/tmp/disk-encryption.key"},
	}

	err := mach.ValidateBootstrapSecretsPaths()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "bootstrap disk encryption key local path does not exist")
	assert.Contains(t, err.Error(), "/nonexistent/disk-encryption.key")
}

func TestValidateBootstrapSecretsPaths_MultipleKeys_AllExist(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	key1 := filepath.Join(tmpDir, "key1")
	key2 := filepath.Join(tmpDir, "key2")

	require.NoError(t, os.WriteFile(key1, []byte("1"), 0600))
	require.NoError(t, os.WriteFile(key2, []byte("2"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{LocalPath: key1, RemotePath: "/tmp/key1"},
		{LocalPath: key2, RemotePath: "/tmp/key2"},
	}

	err := mach.ValidateBootstrapSecretsPaths()

	assert.NoError(t, err)
}

// Command-only disk encryption keys have no local path to stat.
func TestValidateBootstrapSecretsPaths_CommandOnlySkipped(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{Command: "pass show disk/key", RemotePath: "/tmp/disk-encryption.key"},
	}

	assert.NoError(t, mach.ValidateBootstrapSecretsPaths())
}

func TestValidateBootstrapSecretsPaths_MultipleKeys_OneMissing(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	existingKey := filepath.Join(tmpDir, "existing.key")
	require.NoError(t, os.WriteFile(existingKey, []byte("key"), 0600))

	mach := newTestMachine()
	mach.Xpath = xpath.New("fleet/flake/cfg/machine")
	mach.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{LocalPath: existingKey, RemotePath: "/tmp/existing.key"},
		{LocalPath: "/nonexistent/missing.key", RemotePath: "/tmp/missing.key"},
	}

	err := mach.ValidateBootstrapSecretsPaths()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing.key")
	assert.NotContains(t, err.Error(), "existing.key")
}

// --- PostUnmarshalInit ---

func TestPostUnmarshalInit_NilLogsAndState(t *testing.T) {
	t.Parallel()

	mach := &Machine{} // Logs and State are nil

	mach.PostUnmarshalInit()

	assertion := assert.New(t)
	assertion.NotNil(mach.Logs, "Logs should be created")
	assertion.NotNil(mach.State, "State should be created")
}

func TestPostUnmarshalInit_ExistingLogs_GetsInitialized(t *testing.T) {
	t.Parallel()

	// Logs exists but has nil internal fields (e.g. after JSON unmarshal).
	existingLogs := &logs.Logs{}
	mach := &Machine{
		Logs: existingLogs,
	}

	mach.PostUnmarshalInit()

	assertion := assert.New(t)
	assertion.Same(existingLogs, mach.Logs, "existing Logs pointer should be preserved")
	assertion.NotNil(mach.Logs.PhaseLogs, "PhaseLogs should be initialized")
	assertion.NotNil(mach.Logs.TAS, "TAS should be initialized")
}

func TestPostUnmarshalInit_ExistingLogsAndState_Preserved(t *testing.T) {
	t.Parallel()

	existingLogs := logs.New()
	existingState := atomicpointer.New[State]()
	mach := &Machine{
		Logs:  existingLogs,
		State: existingState,
	}

	mach.PostUnmarshalInit()

	assertion := assert.New(t)
	assertion.Same(existingLogs, mach.Logs, "existing Logs should not be replaced")
	assertion.Same(existingState, mach.State, "existing State should not be replaced")
}

func TestPostUnmarshalInit_NilState_Only(t *testing.T) {
	t.Parallel()

	mach := &Machine{
		Logs: logs.New(),
	}

	mach.PostUnmarshalInit()

	assertion := assert.New(t)
	assertion.NotNil(mach.State, "State should be created")
	assertion.NotNil(mach.Logs, "Logs should be preserved")
}

func TestPostUnmarshalInit_NilLogs_ExistingState(t *testing.T) {
	t.Parallel()

	existingState := atomicpointer.New[State]()
	mach := &Machine{
		State: existingState,
	}

	mach.PostUnmarshalInit()

	assertion := assert.New(t)
	assertion.NotNil(mach.Logs, "Logs should be created when nil")
	assertion.Same(existingState, mach.State, "existing State should be preserved")
}

// --- Init ---

func TestInit_CreatesInternalState(t *testing.T) {
	t.Parallel()

	mach := &Machine{Tags: []string{"custom"}}
	mach.Init("test-machine", nil)

	assertion := assert.New(t)
	assertion.NotNil(mach.MetaInspect, "MetaInspect should be created")
	assertion.NotNil(mach.State, "State should be created")
	assertion.NotNil(mach.Logs, "Logs should be created")
	assertion.Equal("test-machine", mach.Name.String())
	assertion.Equal([]string{"custom"}, mach.Tags)
	assertion.Equal([]string{"test-machine"}, mach.ImplicitTags)
}

func TestInitMaterializesMachineDefaults(t *testing.T) {
	t.Parallel()

	mach := &Machine{}
	mach.Init("box", nil)

	assert.Equal(t, "sudo", mach.SudoProgram.String())
	assert.Equal(t, []string{"rsync"}, mach.RsyncCommand)
	assert.Equal(t, []string{"-rcEx", "--mkpath", "--perms"}, mach.RsyncDefaultFlags,
		"rsync must preserve permissions and must not resume partial transfers by default")
	assert.Equal(t, []string{"nixos-generate-config"}, mach.HardwareConfig.Generate.Command)
	assert.Equal(t, []string{"--show-hardware-config", "--no-filesystems"}, mach.HardwareConfig.Generate.Args)
	assert.Equal(t, []string{"curl"}, mach.Bootstrap.Nix.CurlCommand)
	assert.Equal(t, []string{"--fail", "-#", "-L"}, mach.Bootstrap.Nix.CurlDefaultFlags)
	assert.Equal(t, []string{"install", "--no-confirm"}, mach.Bootstrap.Nix.Args)
	assert.Equal(t, []string{"curl"}, mach.Bootstrap.Kexec.CurlCommand)
	assert.Equal(t, []string{"--fail", "-#", "-L"}, mach.Bootstrap.Kexec.CurlDefaultFlags)
	assert.Equal(t, []string{"tar"}, mach.Bootstrap.Kexec.TarCommand)
}

func TestInitKeepsExplicitMachinePolicy(t *testing.T) {
	t.Parallel()

	mach := &Machine{
		SudoProgram:       "doas",
		RsyncCommand:      []string{"rsync-wrapper", "--quiet"},
		RsyncDefaultFlags: []string{},
		HardwareConfig: attributes.HardwareConfig{
			Generate: attributes.Generator{Command: []string{"nixos-facter"}, Args: []string{}},
		},
		Bootstrap: attributes.Bootstrap{
			Nix:   attributes.NixConfig{Args: []string{}, CurlCommand: []string{"curl-wrapper"}},
			Kexec: attributes.KexecConfig{TarCommand: []string{"bsdtar"}},
		},
	}
	mach.Init("box", nil)

	assert.Equal(t, "doas", mach.SudoProgram.String())
	assert.Equal(t, []string{"rsync-wrapper", "--quiet"}, mach.RsyncCommand)
	assert.Equal(t, []string{}, mach.RsyncDefaultFlags)
	assert.Equal(t, []string{"nixos-facter"}, mach.HardwareConfig.Generate.Command)
	assert.Equal(t, []string{}, mach.HardwareConfig.Generate.Args)
	assert.Equal(t, []string{}, mach.Bootstrap.Nix.Args)
	assert.Equal(t, []string{"curl-wrapper"}, mach.Bootstrap.Nix.CurlCommand)
	assert.Equal(t, []string{"bsdtar"}, mach.Bootstrap.Kexec.TarCommand)
}

func TestInit_SetsXpath(t *testing.T) {
	t.Parallel()

	parent := &attributes.Attributes{
		Xpath: xpath.New("fleet/my-flake/my-config"),
	}

	mach := &Machine{}
	mach.Init("my-machine", parent)

	assert.Equal(t, "fleet/my-flake/my-config/my-machine", mach.Xpath.String())
}

func TestInit_OverwritesExistingInternalState(t *testing.T) {
	t.Parallel()

	// Live initialization starts with fresh runtime state.
	oldState := atomicpointer.New[State]()
	oldState.Store(&State{ActiveSSH: SSHTypeBootstrap})

	mach := &Machine{
		State: oldState,
	}

	mach.Init("m1", nil)
	assert.NotSame(t, oldState, mach.State, "State should be replaced with fresh instance")
}
