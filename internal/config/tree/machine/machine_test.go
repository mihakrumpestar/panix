package machine

import (
	"os"
	"path/filepath"
	"strings"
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

func newSSHTestMachine(active SSHType, regular, bootstrap ssh.SSHClient, kexecPort attributes.KexecSSHPort) *Machine {
	mach := newTestMachine()
	mach.State.Store(&State{ActiveSSH: active})
	mach.SSH = regular
	mach.Bootstrap.SSH = bootstrap
	mach.Bootstrap.Kexec.SSHPort = kexecPort

	return mach
}

func TestGetActiveSSH_RegularAndBootstrap(t *testing.T) {
	t.Parallel()

	regular := ssh.SSHClient{
		Hostname:     "10.0.0.1",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/id_ed25519",
	}
	withoutKey := ssh.SSHClient{Hostname: "10.0.0.1", Port: 22, Username: "root"}
	bootstrap := ssh.SSHClient{
		Hostname:     "10.0.0.2",
		Port:         22,
		Username:     "root",
		IdentityFile: "/home/user/.ssh/bootstrap_key",
	}

	tests := []struct {
		name      string
		active    SSHType
		regular   ssh.SSHClient
		bootstrap ssh.SSHClient
		want      ssh.SSHClient
	}{
		{name: "Regular", active: SSHTypeRegular, regular: regular, want: regular},
		{name: "EmptyActiveSSH_DefaultsToRegular", regular: withoutKey, want: withoutKey},
		{name: "Bootstrap", active: SSHTypeBootstrap, bootstrap: bootstrap, want: bootstrap},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSSHTestMachine(tt.active, tt.regular, tt.bootstrap, 0)
			assert.Equal(t, tt.want, mach.GetActiveSSH())
		})
	}
}

// The kexec reconnect path derives its port from KexecConfig.SSHPort; the zero
// value must resolve to ssh.SSHDefaultPort (22), or panix cannot reconnect
// after kexec boot.
func TestGetActiveSSH_Kexec(t *testing.T) {
	t.Parallel()

	regular := ssh.SSHClient{Hostname: "10.0.0.3", Port: 22222, Username: "root"}
	bootstrap := ssh.SSHClient{Hostname: "10.0.0.3", Port: 22, Username: "root", IdentityFile: "/home/user/.ssh/bootstrap_key"}
	fallback := ssh.SSHClient{Hostname: "10.0.0.4", Port: 22222, Username: "root", IdentityFile: "/home/user/.ssh/regular_key"}
	otherRegular := ssh.SSHClient{Hostname: "regular-host", Port: 22222, Username: "regular-user"}
	otherBootstrap := ssh.SSHClient{Hostname: "bootstrap-host", Port: 22, Username: "bootstrap-user", IdentityFile: "/bootstrap_key"}

	tests := []struct {
		name      string
		regular   ssh.SSHClient
		bootstrap ssh.SSHClient
		kexecPort attributes.KexecSSHPort
		want      ssh.SSHClient
		wantPort  uint16
	}{
		{name: "DefaultSSHPort", regular: regular, bootstrap: bootstrap, want: bootstrap, wantPort: 22},
		{
			name: "CustomSSHPort", regular: regular, bootstrap: bootstrap,
			kexecPort: 22222, want: bootstrap, wantPort: 22222,
		},
		{name: "BootstrapSSHNotInitialized_DefaultPort", regular: fallback, want: fallback, wantPort: 22},
		{
			name: "BootstrapSSHNotInitialized_CustomPort", regular: fallback,
			kexecPort: 2222, want: fallback, wantPort: 2222,
		},
		{
			name: "BootstrapSSHTakesPrecedenceOverRegular", regular: otherRegular, bootstrap: otherBootstrap,
			kexecPort: 22, want: otherBootstrap, wantPort: 22,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSSHTestMachine(SSHTypeKexec, tt.regular, tt.bootstrap, tt.kexecPort)
			want := tt.want
			want.Port = tt.wantPort

			assert.Equal(t, want, mach.GetActiveSSH())
		})
	}
}

func TestGetActiveSSH_Kexec_SSHPortScenarios(t *testing.T) {
	t.Parallel()

	regular := ssh.SSHClient{Hostname: "10.0.0.5", Port: 22222, Username: "root"}
	bootstrap := ssh.SSHClient{Hostname: "10.0.0.5", Port: 22, Username: "root", IdentityFile: "/key"}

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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSSHTestMachine(SSHTypeKexec, regular, bootstrap, tt.sshPort)
			result := mach.GetActiveSSH()

			assert.Equal(t, tt.expectedPort, result.Port)
			assert.Equal(t, "10.0.0.5", result.Hostname)
		})
	}
}

func TestGetActiveSSH_Kexec_DoesNotMutateOriginalSSHClient(t *testing.T) {
	t.Parallel()

	// GetActiveSSH must return a copy: mutating it must not affect the originals.
	bootstrap := ssh.SSHClient{Hostname: "10.0.0.6", Port: 22, Username: "root", IdentityFile: "/key"}
	mach := newSSHTestMachine(SSHTypeKexec, ssh.SSHClient{}, bootstrap, 22222)

	result := mach.GetActiveSSH()
	result.Port = 9999 // mutate the returned copy

	assert.Equal(t, uint16(22), mach.Bootstrap.SSH.Port, "original Bootstrap.SSH.Port must not be mutated")
}

func TestGetActiveSSH_PanicsWhenNoSSHInitialized(t *testing.T) {
	t.Parallel()

	tests := []struct {
		active    SSHType
		kexecPort attributes.KexecSSHPort
	}{
		{active: SSHTypeRegular},
		{active: SSHTypeBootstrap},
		{active: SSHTypeKexec, kexecPort: 22},
	}

	for _, tt := range tests {
		t.Run(string(tt.active), func(t *testing.T) {
			t.Parallel()

			mach := newSSHTestMachine(tt.active, ssh.SSHClient{}, ssh.SSHClient{}, tt.kexecPort)

			assert.Panics(t, func() { mach.GetActiveSSH() })
		})
	}
}

func TestMaybeSudo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		program    attributes.SudoProgram
		inspection *MetaInspect
		want       string
	}{
		{name: "IsRoot", inspection: &MetaInspect{IsRoot: true}},
		{name: "NotRoot_DefaultSudo", inspection: &MetaInspect{}, want: "sudo"},
		{name: "CustomSudoProgram", program: "doas", inspection: &MetaInspect{}, want: "doas"},
		{name: "IsRootIgnoresSudoProgram", program: "doas", inspection: &MetaInspect{IsRoot: true}},
		{name: "NilMetaInspectFailsClosed", want: "sudo"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newTestMachine()
			mach.SudoProgram = tt.program
			mach.MetaInspect.Store(tt.inspection)

			if tt.inspection == nil {
				require.Nil(t, mach.MetaInspect.Load(), "precondition: nothing stored in the atomic")
			}

			assertSudoPrefix(t, tt.want, mach.MaybeSudo())
		})
	}
}

func assertSudoPrefix(t *testing.T, want string, got []string) {
	t.Helper()

	if want == "" {
		assert.Empty(t, got)

		return
	}

	assert.Equal(t, []string{want}, got)
}

func TestMaybeSudoFor_EmptyUserDelegatesToMaybeSudo(t *testing.T) {
	t.Parallel()

	mach := newTestMachine()
	mach.MetaInspect.Store(&MetaInspect{IsRoot: false})

	assert.Equal(t, mach.MaybeSudo(), mach.MaybeSudoFor(""))

	mach.MetaInspect.Store(&MetaInspect{IsRoot: true})
	assert.Equal(t, mach.MaybeSudo(), mach.MaybeSudoFor(""))
}

// Named non-root target users need elevation even when the SSH user is root:
// su -l drops privileges to run as that user.
func TestMaybeSudoFor_NamedUser(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		user    string
		program attributes.SudoProgram
		isRoot  bool
		want    string
	}{
		{name: "NonRootUser", user: "alice", want: "sudo"},
		{name: "IndependentOfSSHRootness", user: "bob", isRoot: true, want: "sudo"},
		{name: "RootUserNeedsNoElevation", user: "root", program: "doas"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newTestMachine()
			mach.SudoProgram = tt.program
			mach.MetaInspect.Store(&MetaInspect{IsRoot: tt.isRoot})

			assertSudoPrefix(t, tt.want, mach.MaybeSudoFor(tt.user))
		})
	}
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

type transferPathCase struct {
	name         string
	sources      []attributes.TransferSource
	wantMissing  []string
	wantExcluded string
}

func TestValidateSecretsPaths(t *testing.T) {
	t.Parallel()

	localDir := t.TempDir()
	secretDir := filepath.Join(localDir, "secrets")
	require.NoError(t, os.Mkdir(secretDir, 0o700))

	fileAndCommand := testTransferFile(t, localDir, "/etc", "secret.key")
	fileAndCommand.Command = "cat $PANIX_SECRET_LOCAL_PATH"
	commandOnly := attributes.TransferSource{Command: "echo secret", RemotePath: "/etc/command.key"}
	missing := attributes.TransferSource{LocalPath: filepath.Join(localDir, "missing", "secret.key"), RemotePath: "/etc/secret.key"}

	tests := append(commonTransferPathCases(t, "/etc", "secret.key", "vault kv get -field=password secret/app"),
		transferPathCase{
			name:    "ExistingDirectory",
			sources: []attributes.TransferSource{{LocalPath: secretDir, RemotePath: "/etc/secrets"}},
		},
		transferPathCase{
			// A local path still gets checked when it is also passed to a command.
			name:    "LocalPathAndCommand",
			sources: []attributes.TransferSource{fileAndCommand},
		},
		transferPathCase{
			name:        "CommandOnlyDoesNotMaskMissingPath",
			sources:     []attributes.TransferSource{commandOnly, missing},
			wantMissing: []string{missing.LocalPath},
		},
	)

	runTransferPathCases(t, tests, "fleet/flake/cfg/machine: secrets local path does not exist: ",
		func(mach *Machine, sources []attributes.TransferSource) error {
			mach.Secrets = sources

			return mach.ValidateSecretsPaths()
		})
}

func TestValidateBootstrapSecretsPaths(t *testing.T) {
	t.Parallel()

	tests := commonTransferPathCases(t, "/tmp", "disk-encryption.key", "pass show disk/key")
	runTransferPathCases(t, tests, "fleet/flake/cfg/machine: bootstrap disk encryption key local path does not exist: ",
		func(mach *Machine, sources []attributes.TransferSource) error {
			mach.Bootstrap.DiskEncryptionKeys = sources

			return mach.ValidateBootstrapSecretsPaths()
		})
}

func commonTransferPathCases(t *testing.T, remoteDir, filename, command string) []transferPathCase {
	t.Helper()

	localDir := t.TempDir()
	file := testTransferFile(t, localDir, remoteDir, filename)
	key1 := testTransferFile(t, localDir, remoteDir, "key1")
	key2 := testTransferFile(t, localDir, remoteDir, "key2")
	existing := testTransferFile(t, localDir, remoteDir, "existing.key")
	commandOnly := attributes.TransferSource{Command: command, RemotePath: file.RemotePath}
	missingFile := attributes.TransferSource{LocalPath: filepath.Join(localDir, "missing", filename), RemotePath: file.RemotePath}
	missingFileAndCommand := missingFile
	missingFileAndCommand.Command = "cat $PANIX_SECRET_LOCAL_PATH"
	missingKey := attributes.TransferSource{LocalPath: filepath.Join(localDir, "missing.key"), RemotePath: filepath.Join(remoteDir, "missing.key")}

	return []transferPathCase{
		{name: "NoSources"},
		{name: "ExistingFile", sources: []attributes.TransferSource{file}},
		{name: "CommandOnlySkipped", sources: []attributes.TransferSource{commandOnly}},
		{name: "MultipleSources_AllExist", sources: []attributes.TransferSource{key1, key2}},
		{
			name:        "NonExistentFile",
			sources:     []attributes.TransferSource{missingFile},
			wantMissing: []string{missingFile.LocalPath},
		},
		{
			name:         "MultipleSources_OneMissing",
			sources:      []attributes.TransferSource{existing, missingKey},
			wantMissing:  []string{missingKey.LocalPath},
			wantExcluded: "existing.key",
		},
		{
			name:        "MultipleMissingPathsReportedInOrder",
			sources:     []attributes.TransferSource{missingKey, file, missingFileAndCommand},
			wantMissing: []string{missingKey.LocalPath, missingFile.LocalPath},
		},
	}
}

func testTransferFile(t *testing.T, localDir, remoteDir, name string) attributes.TransferSource {
	t.Helper()

	localPath := filepath.Join(localDir, name)
	require.NoError(t, os.WriteFile(localPath, []byte("fixture"), 0o600))

	return attributes.TransferSource{LocalPath: localPath, RemotePath: filepath.Join(remoteDir, name)}
}

func runTransferPathCases(
	t *testing.T, tests []transferPathCase, diagnostic string,
	validate func(*Machine, []attributes.TransferSource) error,
) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := &Machine{Attributes: attributes.Attributes{Xpath: xpath.New("fleet/flake/cfg/machine")}}

			err := validate(mach, tt.sources)
			if len(tt.wantMissing) == 0 {
				assert.NoError(t, err)

				return
			}

			var messages []string
			for _, path := range tt.wantMissing {
				messages = append(messages, diagnostic+path)
			}

			require.EqualError(t, err, strings.Join(messages, "\n"))

			if tt.wantExcluded != "" {
				assert.NotContains(t, err.Error(), tt.wantExcluded)
			}
		})
	}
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
	assertion.Equal("test-machine", mach.Xpath.String())
	assertion.Equal([]string{"custom"}, mach.Tags)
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
