package ssh

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevinburke/ssh_config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
)

const testUserKnownHosts = KnownHostsFile("/home/user/.ssh/known_hosts")

func TestResolveHostname(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		client   SSHClient
		hostname string
		alias    bool
	}{
		{"all fields unset", SSHClient{}, "machine-name", true},
		{"hostname set", SSHClient{Hostname: "explicit.host"}, "explicit.host", false},
		{"port set", SSHClient{Port: 2222}, "machine-name", false},
		{"username set", SSHClient{Username: "deploy"}, "machine-name", false},
		{"identity file set", SSHClient{IdentityFile: "/home/user/.ssh/key"}, "machine-name", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := tt.client
			client.resolveHostname("machine-name")
			assert.Equal(t, tt.alias, client.hostnameIsAlias)
			assert.Equal(t, tt.hostname, client.Hostname)
		})
	}
}

func TestApplyDefaults(t *testing.T) {
	t.Parallel()

	client := SSHClient{}
	client.applyDefaults()
	assertSSHUserPort(t, client, SSHDefaultUsername, SSHDefaultPort)
}

func TestApplyDefaults_PreservesExisting(t *testing.T) {
	t.Parallel()

	client := SSHClient{Username: "deploy", Port: 2222}
	client.applyDefaults()
	assertSSHUserPort(t, client, "deploy", 2222)
}

func TestIsInitialized(t *testing.T) {
	t.Parallel()

	assert.False(t, SSHClient{}.IsInitialized())
	assert.True(t, SSHClient{Hostname: "example.com"}.IsInitialized())
}

func TestIsLocal(t *testing.T) {
	t.Parallel()

	assert.True(t, SSHClient{Hostname: "localhost", isLocal: true}.IsLocal())
	assert.False(t, SSHClient{Hostname: "remote.host", isLocal: false}.IsLocal())
}

func TestPortString(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "22", SSHClient{Port: 22}.PortString())
	assert.Equal(t, "2222", SSHClient{Port: 2222}.PortString())
}

func TestHostPortString(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "example.com:22", SSHClient{Hostname: "example.com", Port: 22}.HostPortString())
	assert.Equal(t, "192.168.1.1:2222", SSHClient{Hostname: "192.168.1.1", Port: 2222}.HostPortString())
}

func assertSSHUserPort(t *testing.T, client SSHClient, user string, port uint16) {
	t.Helper()

	assert.Equal(t, user, client.Username)
	assert.Equal(t, port, client.Port)
}

func assertSSHClientParams(t *testing.T, client SSHClient, host, user string, port uint16) {
	t.Helper()

	assert.Equal(t, host, client.Hostname)
	assertSSHUserPort(t, client, user, port)
}

func decodeTestSSHConfig(t *testing.T, alias string, directives ...string) *SSHConfig {
	t.Helper()

	content := "Host " + alias + "\n    " + strings.Join(directives, "\n    ") + "\n"
	cfg, err := ssh_config.Decode(strings.NewReader(content))
	require.NoError(t, err)

	return &SSHConfig{sshConfig: cfg}
}

func initTestSSHClient(t *testing.T, client SSHClient, machine, local string) SSHClient {
	t.Helper()

	require.NoError(t, client.Init(machine, local, nixver.Info{}, ""))

	return client
}

func TestInit_ResolveHostnameAlias(t *testing.T) {
	t.Parallel()

	sshCfg := decodeTestSSHConfig(t, "my-alias", "HostName 10.0.0.1", "User deploy", "Port 2222")
	client := initTestSSHClient(t, SSHClient{}, "my-alias", "localhost")
	require.NoError(t, sshCfg.RetrieveFullParamsFromSSHConfig(&client))

	// TCP checks use the resolved IP, while SSH and Nix still use the alias.
	assert.True(t, client.hostnameIsAlias)
	assertSSHClientParams(t, client, "10.0.0.1", "deploy", 2222)
	assert.Equal(t, "my-alias", client.SSHTarget())
	assert.Equal(t, "ssh-ng://my-alias", client.NixStoreURL())
}

func TestInit_ExplicitHostname(t *testing.T) {
	t.Parallel()

	client := initTestSSHClient(t, SSHClient{Hostname: "192.168.1.1", Port: 2222, Username: "deploy"}, "machine-name", "localhost")
	assert.False(t, client.hostnameIsAlias)
	assertSSHClientParams(t, client, "192.168.1.1", "deploy", 2222)
}

func TestInit_IsLocal(t *testing.T) {
	t.Parallel()

	client := initTestSSHClient(t, SSHClient{Hostname: "this-machine"}, "machine-name", "this-machine")
	assert.True(t, client.IsLocal())
}

func TestInit_IsRemote(t *testing.T) {
	t.Parallel()

	client := initTestSSHClient(t, SSHClient{Hostname: "remote-host"}, "machine-name", "this-machine")
	assert.False(t, client.IsLocal())
}

func TestInit_LocalAlias_NoSSHConfigNeeded(t *testing.T) {
	t.Parallel()

	// An unset SSH client uses the machine name as an alias, but a local
	// machine does not need SSH config resolution.
	client := initTestSSHClient(t, SSHClient{}, "this-machine", "this-machine")
	assert.True(t, client.hostnameIsAlias)
	assert.True(t, client.IsLocal())
	assertSSHClientParams(t, client, "this-machine", SSHDefaultUsername, SSHDefaultPort)
}

//nolint:paralleltest // Isolate HOME from the real SSH config.
func TestInit_RemoteAlias_NilSSHConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Missing SSH config is not fatal: the remote alias remains unresolved.
	client := initTestSSHClient(t, SSHClient{}, "remote-alias", "this-machine")
	assert.True(t, client.hostnameIsAlias)
	assert.False(t, client.IsLocal())

	account, err := user.Current()
	require.NoError(t, err)
	assertSSHClientParams(t, client, "remote-alias", account.Username, SSHDefaultPort)
}

//nolint:paralleltest // Isolate HOME and the SSH control cache.
func TestInitSharesTheSelectedSSHConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	prepareControlSocketCache(t)

	const alias = "server"

	require.NoError(t, os.Mkdir(filepath.Join(home, ".ssh"), 0o700))
	writeSSHConfigFixture(t, filepath.Join(home, ".ssh", "config"), "Host server\n HostName 192.0.2.1\n")

	config := filepath.Join(home, "alternate 'config'")
	writeSSHConfigFixture(t, config, "Host server\n HostName 192.0.2.2\n User deploy\n Port 2222\n")

	override := filepath.Join(home, "override")
	writeSSHConfigFixture(t, override, "Host server\n HostName 192.0.2.3\n User other\n Port 2223\n")

	nixOpts := "-Fpreset -F " + shellquote.Quote(config)
	for _, tt := range []struct {
		name, nixOpts, configFile, host, user string
		flags                                 []string
		port                                  uint16
	}{
		{name: "inherited", nixOpts: nixOpts, configFile: config, host: "192.0.2.2", user: "deploy", port: 2222},
		{name: "explicit", nixOpts: nixOpts, flags: []string{"-vF" + override}, configFile: override, host: "192.0.2.3", user: "other", port: 2223},
		{name: "no files", nixOpts: "-F NONE", configFile: "none", host: alias, port: 22},
		{name: "normal config files", host: "192.0.2.1", port: 22},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := SSHClient{ExtraFlags: tt.flags}
			require.NoError(t, client.Init(alias, "local-test", nixver.Info{}, tt.nixOpts))
			assert.Equal(t, alias, client.SSHTarget())
			assert.Equal(t, "ssh-ng://"+alias, client.NixStoreURL())
			assert.Equal(t, tt.host, client.Hostname)
			assert.Equal(t, tt.port, client.Port)

			if tt.user != "" {
				assert.Equal(t, tt.user, client.Username)
			}

			sshArgs := client.MaybeSSHCommandArguments()
			direct, err := scanSSHArgs(sshArgs)
			require.NoError(t, err)
			assert.Equal(t, tt.configFile, direct.configFile)

			encoded, err := client.NixSSHOptions(tt.nixOpts)
			require.NoError(t, err)
			nixArgs, err := splitNixSSHArgs(encoded, nixver.Info{})
			require.NoError(t, err)
			nixOpts, err := scanSSHArgs(nixArgs)
			require.NoError(t, err)
			assert.Equal(t, direct.configFile, nixOpts.configFile)

			if tt.configFile != "" {
				assert.NotContains(t, sshArgs, "ControlMaster=auto", "alternate configs must not reuse the default socket")
				assert.NotContains(t, nixArgs, "ControlMaster=auto")
			}
		})
	}
}

func TestInitExpandsHostNameTokenFromSelectedConfig(t *testing.T) {
	t.Parallel()

	config := filepath.Join(t.TempDir(), "ssh-config")
	writeSSHConfigFixture(t, config, "Host app\n HostName %h.example.test\n User deploy\n Port 2222\n")

	client := SSHClient{}
	require.NoError(t, client.Init("app", "local-test", nixver.Info{}, "-F "+shellquote.Quote(config)))
	assertSSHClientParams(t, client, "app.example.test", "deploy", 2222)
	assert.Equal(t, "app", client.SSHTarget())
	assert.Equal(t, "ssh-ng://app", client.NixStoreURL())
}

func TestInitDoesNotInvokeSSHConfigHooks(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "ssh-config")
	probe := filepath.Join(dir, "ssh-invoked")
	hook := filepath.Join(dir, "hook-invoked")

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	//nolint:gosec // The stub must be executable to detect accidental SSH calls.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\n: > '"+probe+"'\n"), 0o700))
	writeSSHConfigFixture(t, config, "Host app\n HostName %h.example.test\n User deploy\n Port 2222\n"+
		"Match exec \"touch '"+hook+"'\"\n Port 1234\n")

	client := SSHClient{}
	require.NoError(t, client.Init("app", "local-test", nixver.Info{}, "-F "+shellquote.Quote(config)))
	assert.NoFileExists(t, probe)
	assert.NoFileExists(t, hook)
}

func TestInitRejectsEndpointOverridesFromMachineFlags(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"-vp2222"},
		{"-l", "redacted-user"},
		{"-o", "HostName=redacted-host.test"},
		{"-oPORT 2222"},
		{"-o", `"User" redacted-user`},
		{"-Fnone", "-oHostName=redacted-host.test"},
	} {
		client := SSHClient{Hostname: "app.example.test", ExtraFlags: args}

		err := client.Init("app", "local-test", nixver.Info{}, "")
		if assert.ErrorContains(t, err, "ssh.extra_flags cannot set HostName, User or Port") {
			assert.NotContains(t, err.Error(), "redacted-")
		}
	}
}

func writeSSHConfigFixture(t *testing.T, path, config string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(config), 0o600))
}

func TestKnownHostsFile_IsTemporary(t *testing.T) {
	t.Parallel()

	assert.False(t, KnownHostsFile("").IsTemporary())
	assert.False(t, KnownHostsFile(filepath.Join(os.TempDir(), "panix-knownhosts-1234")).IsTemporary(),
		"a path that panix did not create must never be considered auto-owned")
	assert.False(t, testUserKnownHosts.IsTemporary())
}

func TestKnownHostsFile_Create_Provided(t *testing.T) {
	t.Parallel()

	provided := testUserKnownHosts
	require.NoError(t, provided.Create())
	assert.Equal(t, testUserKnownHosts, provided)
}

func createAutoKnownHostsFile(t *testing.T) (*KnownHostsFile, string) {
	t.Helper()

	knownHosts := new(KnownHostsFile)
	require.NoError(t, knownHosts.Create())
	t.Cleanup(func() {
		if *knownHosts != "" {
			knownHosts.RemoveIfTemporary()
		}
	})

	return knownHosts, string(*knownHosts)
}

func assertKnownHostsFile(t *testing.T, path string) {
	t.Helper()

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.False(t, info.IsDir())
}

func TestKnownHostsFile_Create_Auto(t *testing.T) {
	t.Parallel()

	knownHosts, path := createAutoKnownHostsFile(t)
	assert.True(t, knownHosts.IsTemporary())
	assertKnownHostsFile(t, path)
}

func TestKnownHostsFile_RemoveIfTemporary_NotAuto(t *testing.T) {
	t.Parallel()

	k := testUserKnownHosts
	k.RemoveIfTemporary() // should be a no-op
}

func TestKnownHostsFile_RemoveIfTemporary_Empty(t *testing.T) {
	t.Parallel()

	var k KnownHostsFile
	k.RemoveIfTemporary() // should be a no-op
}

func TestKnownHostsFile_UserPathUnderTempPrefixNotAuto(t *testing.T) {
	t.Parallel()

	// A user-supplied file under a temp-like directory must not be treated as
	// auto-created: the old prefix check would delete it.
	path := filepath.Join(t.TempDir(), "known_hosts")
	require.NoError(t, os.WriteFile(path, []byte("example.com ssh-ed25519 AAAA\n"), 0o600))

	k := KnownHostsFile(path)
	require.False(t, k.IsTemporary(), "user-supplied file must not be auto-owned")

	k.RemoveIfTemporary()
	assert.FileExists(t, path, "user-supplied known_hosts file must never be deleted")

	// The raw prefix case (/tmpfoo vs /tmp) must also not match.
	assert.False(t, KnownHostsFile("/tmpfoo/known_hosts").IsTemporary())
}

func TestKnownHostsFile_CreateThenRemoveAuto(t *testing.T) {
	t.Parallel()

	knownHosts, path := createAutoKnownHostsFile(t)
	require.True(t, knownHosts.IsTemporary())
	knownHosts.RemoveIfTemporary()

	assert.NoFileExists(t, path, "panix-created known_hosts file should be removed")
	assert.False(t, KnownHostsFile(path).IsTemporary(), "ownership of the removed path must be forgotten")
	assert.Empty(t, string(*knownHosts), "removed auto file path must be forgotten for the next Create")
}

func TestKnownHostsFile_CreateAfterRemoveAutoRecreatesAndRecords(t *testing.T) {
	t.Parallel()

	knownHosts, firstPath := createAutoKnownHostsFile(t)
	require.True(t, knownHosts.IsTemporary())
	knownHosts.RemoveIfTemporary()
	require.NoFileExists(t, firstPath)

	// A workflow restart calls Create again after RemoveIfTemporary. It must create a
	// fresh file that is recorded and therefore removable later.
	require.NoError(t, knownHosts.Create())

	secondPath := string(*knownHosts)
	assert.NotEmpty(t, secondPath)
	assert.NotEqual(t, firstPath, secondPath)
	assert.True(t, knownHosts.IsTemporary(), "second auto-created file must be recorded as panix-owned")
	assertKnownHostsFile(t, secondPath)

	knownHosts.RemoveIfTemporary()
	assert.NoFileExists(t, secondPath, "second auto-created file must be removable")
	assert.False(t, knownHosts.IsTemporary())
}

func TestSSHConfig_RetrieveFullParamsFromSSHConfig(t *testing.T) {
	t.Parallel()

	client, err := retrieveTestSSHConfigParams(t, "HostName 192.168.1.100", "Port 2222", "User deploy")
	require.NoError(t, err)
	assertSSHClientParams(t, client, "192.168.1.100", "deploy", 2222)
}

func TestSSHConfig_RetrieveFullParamsFromSSHConfig_MissingHostname(t *testing.T) {
	t.Parallel()

	client, err := retrieveTestSSHConfigParams(t, "User deploy", "Port 2222")
	require.NoError(t, err)
	assertSSHClientParams(t, client, "my-server", "deploy", 2222)
}

func TestSSHConfig_RetrieveFullParamsFromSSHConfig_EscapedHostName(t *testing.T) {
	t.Parallel()

	client, err := retrieveTestSSHConfigParams(t, "HostName %%h.%h.test")
	require.NoError(t, err)
	assert.Equal(t, "%h.my-server.test", client.Hostname)
}

func TestSSHConfig_RetrieveFullParamsFromSSHConfig_NilReceiver(t *testing.T) {
	t.Parallel()

	var sshCfg *SSHConfig

	assert.NoError(t, sshCfg.RetrieveFullParamsFromSSHConfig(&SSHClient{Hostname: "my-server"}))
}

func TestSSHConfig_RetrieveFullParamsFromSSHConfig_PartialConfig(t *testing.T) {
	t.Parallel()

	client, err := retrieveTestSSHConfigParams(t, "HostName 10.0.0.1")
	require.NoError(t, err)
	assertSSHClientParams(t, client, "10.0.0.1", "", 0)
}

func retrieveTestSSHConfigParams(t *testing.T, directives ...string) (SSHClient, error) {
	t.Helper()

	const alias = "my-server"

	sshCfg := decodeTestSSHConfig(t, alias, directives...)
	client := SSHClient{Hostname: alias, hostnameIsAlias: true}
	err := sshCfg.RetrieveFullParamsFromSSHConfig(&client)

	return client, err
}

func TestConstants(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "root", SSHDefaultUsername)
	assert.Equal(t, 22, SSHDefaultPort)
}
