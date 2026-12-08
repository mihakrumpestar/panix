package ssh

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/nixver"
)

const testIdentityFile = "/home/user/.ssh/id_ed25519"

// Direct SSH passes distinct argv elements. Nix receives the shared options in
// one environment assignment, without the direct user/port/identity flags.
//
//nolint:paralleltest // all cases share the synthetic SSH cache via t.Setenv
func TestSSHOptionComposition(t *testing.T) {
	cache := prepareControlSocketCache(t)
	multiplex := []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(cache, "panix", "ssh", "%C"),
		"-o", "ControlPersist=60",
	}

	for _, tt := range sshOptionCases() {
		t.Run(tt.name, func(t *testing.T) {
			client := optionTestClient(tt.client)

			shared := slices.Concat(tt.earlyOptions, tt.hostKey, multiplex)
			if !client.DisableAutoAddHostKey && !client.DisableStrictKeyChecking {
				shared = append(shared, "-o", "StrictHostKeyChecking=accept-new")
			}

			assert.Equal(t, slices.Concat(tt.connection, shared), client.MaybeSSHCommandArguments())
			nixOptions, err := client.NixSSHOptions("")
			require.NoError(t, err)
			nixArgs, err := splitNixSSHArgs(nixOptions, nixver.Info{})
			require.NoError(t, err)
			assert.Equal(t, shared, nixArgs)
		})
	}
}

func TestNixSSHOptionsKeepsConnectionPolicy(t *testing.T) {
	t.Parallel()

	client := optionTestClient(SSHClient{KnownHostsFile: "/managed/known-hosts"})
	opts, err := client.NixSSHOptions("-o UserKnownHostsFile=/other/known-hosts -o StrictHostKeyChecking=yes")
	require.NoError(t, err)

	args, err := splitNixSSHArgs(opts, nixver.Info{})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"-o", "UserKnownHostsFile=/managed/known-hosts",
		"-o", "UserKnownHostsFile=/other/known-hosts",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "StrictHostKeyChecking=accept-new",
	}, args)

	_, err = client.NixSSHOptions("-o User=nix-only-user")
	require.ErrorContains(t, err, "cannot set HostName, User or Port")
}

type sshOptionCase struct {
	name         string
	client       SSHClient
	connection   []string
	earlyOptions []string
	hostKey      []string
}

func sshOptionCases() []sshOptionCase {
	const knownHosts = "/tmp/panix-knownhosts-test"

	direct := []string{"-l", "root", "-p", "22"}
	withKey := slices.Concat(direct, []string{"-i", testIdentityFile})
	disableStrict := []string{"-o", "UserKnownHostsFile=/dev/null", "-o", "StrictHostKeyChecking=no"}
	identitiesOnly := []string{"-o", "IdentitiesOnly=yes"}
	knownHostsArgs := []string{"-o", "UserKnownHostsFile=" + knownHosts}
	extra := []string{"-o", "StrictHostKeyChecking=yes", "-v", "-o", "Compression=yes"}

	return []sshOptionCase{
		{"defaults", SSHClient{}, direct, nil, nil},
		{"strict checking disabled", SSHClient{DisableStrictKeyChecking: true}, direct, nil, disableStrict},
		{
			"strict checking disabled with an identity",
			SSHClient{DisableStrictKeyChecking: true, IdentityFile: testIdentityFile},
			withKey, identitiesOnly, disableStrict,
		},
		{
			"strict checking disabled overrides known hosts",
			SSHClient{DisableStrictKeyChecking: true, KnownHostsFile: knownHosts},
			direct, nil, disableStrict,
		},
		{
			"known hosts with accept-new", SSHClient{KnownHostsFile: knownHosts}, direct, nil,
			knownHostsArgs,
		},
		{
			"known hosts without accept-new", SSHClient{KnownHostsFile: knownHosts, DisableAutoAddHostKey: true},
			direct, nil, knownHostsArgs,
		},
		{"no auto-add without known hosts", SSHClient{DisableAutoAddHostKey: true}, direct, nil, nil},
		{"identity file", SSHClient{IdentityFile: testIdentityFile}, withKey, identitiesOnly, nil},
		{"alias omits connection options", SSHClient{hostnameIsAlias: true}, nil, nil, nil},
		{"alias with identity omits identities-only", SSHClient{hostnameIsAlias: true, IdentityFile: testIdentityFile}, nil, nil, nil},
		{"extra flags precede panix defaults", SSHClient{ExtraFlags: slices.Clone(extra)}, direct, extra, nil},
		{
			"space in a value stays one direct SSH argument",
			SSHClient{KnownHostsFile: "/home/user/.ssh/known hosts"},
			direct, nil, []string{"-o", "UserKnownHostsFile=/home/user/.ssh/known hosts"},
		},
	}
}

func optionTestClient(options SSHClient) SSHClient {
	options.Hostname, options.Username, options.Port = "example.com", "root", 22

	return options
}

func prepareControlSocketCache(t *testing.T) string {
	t.Helper()

	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("TMPDIR", t.TempDir())

	// Any fallback belongs to this test's TempDir, not the process-wide cache.
	previous := fallbackControlSocketDir
	fallbackControlSocketDir = sync.OnceValues(createFallbackControlSocketDir)

	t.Cleanup(func() {
		fallbackControlSocketDir = previous
	})

	return cacheRoot
}

func prepareUnsecurableCacheDir(t *testing.T) string {
	t.Helper()

	cacheRoot := prepareControlSocketCache(t)
	// A regular file in place of "panix" prevents directory creation.
	require.NoError(t, os.WriteFile(filepath.Join(cacheRoot, "panix"), []byte("not a directory"), 0o600))

	return cacheRoot
}

func privateControlSocketPath(t *testing.T) string {
	t.Helper()

	socketPath, ok := optionTestClient(SSHClient{}).controlSocketPath()
	require.True(t, ok)

	info, err := os.Stat(filepath.Dir(socketPath))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "control socket directory must be private")

	return socketPath
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlSocketPath_PrivatePerUser(t *testing.T) {
	cacheRoot := prepareControlSocketCache(t)
	t.Setenv("HOME", t.TempDir())

	assert.Equal(t, filepath.Join(cacheRoot, "panix", "ssh", "%C"), privateControlSocketPath(t),
		"control path must use OpenSSH's connection hash in the private test cache")
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlSocketPath_FallsBackToPrivateTempDir(t *testing.T) {
	cacheRoot := prepareUnsecurableCacheDir(t)
	socketPath := privateControlSocketPath(t)
	dir := filepath.Dir(socketPath)

	assert.True(t, strings.HasSuffix(socketPath, "%C"), "fallback must keep the %C token")
	assert.True(t, strings.HasPrefix(filepath.Base(dir), "panix-ssh-"), "fallback must use a private MkdirTemp directory")
	assert.NotEqual(t, cacheRoot, dir)
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlMasterArgs_DisabledWhenNoPrivateDirAvailable(t *testing.T) {
	prepareUnsecurableCacheDir(t)

	// Point TMPDIR at a missing directory so MkdirTemp fails as well.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	client := optionTestClient(SSHClient{})
	assert.Empty(t, client.controlMasterArgs(), "ControlMaster must be disabled rather than using an insecure path")

	socketPath, ok := client.controlSocketPath()
	assert.False(t, ok)
	assert.Empty(t, socketPath)

	client.DisableAutoAddHostKey = true
	opts, err := client.NixSSHOptions("")
	require.NoError(t, err)
	assert.Empty(t, opts)
}

func TestNixStoreURL_Alias(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		info nixver.Info
	}{
		{"Nix", nixver.Info{}},
		{"Lix", *lixInfo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := SSHClient{Hostname: "my-server", hostnameIsAlias: true, nixInfo: tt.info}
			assertStoreURL(t, client, "ssh-ng://my-server", "?")
		})
	}
}

func TestNixStoreURL_AliasWithResolvedIP(t *testing.T) {
	t.Parallel()

	// After SSH config resolution: Hostname=IP, alias=machine name
	client := SSHClient{
		Hostname:        "10.0.0.1",
		Port:            22,
		hostnameIsAlias: true,
		alias:           "my-server",
	}

	assert.Equal(t, "ssh-ng://my-server", client.NixStoreURL(), "should use alias not resolved IP")
	assert.Equal(t, "10.0.0.1:22", client.HostPortString(), "HostPortString should use resolved IP")
	assert.Equal(t, "my-server", client.SSHTarget(), "SSHTarget should return alias")
}

func TestNixStoreURL_ExplicitHost(t *testing.T) {
	t.Parallel()

	const builderKey = "/home/user/.ssh/builder_key"

	for _, tt := range []struct {
		name           string
		user           string
		port           uint16
		key            string
		nixURL         string
		lixURL         string
		mountSeparator string
	}{
		{
			name: "defaults", user: SSHDefaultUsername, port: SSHDefaultPort,
			nixURL: "ssh-ng://root@192.168.1.50:22",
			lixURL: "ssh-ng://root@192.168.1.50?port=22",
		},
		{
			name: "custom user", user: "deploy", port: SSHDefaultPort,
			nixURL: "ssh-ng://deploy@192.168.1.50:22",
			lixURL: "ssh-ng://deploy@192.168.1.50?port=22",
		},
		{
			name: "custom port", user: "root", port: 2222,
			nixURL: "ssh-ng://root@192.168.1.50:2222",
			lixURL: "ssh-ng://root@192.168.1.50?port=2222",
		},
		{
			name: "identity file", user: SSHDefaultUsername, port: SSHDefaultPort, key: testIdentityFile,
			nixURL:         "ssh-ng://root@192.168.1.50:22?ssh-key=" + testIdentityFile,
			lixURL:         "ssh-ng://root@192.168.1.50?port=22&ssh-key=" + testIdentityFile,
			mountSeparator: "&",
		},
		{
			name: "all custom", user: "builder", port: 2222, key: builderKey,
			nixURL: "ssh-ng://builder@192.168.1.50:2222?ssh-key=" + builderKey,
			lixURL: "ssh-ng://builder@192.168.1.50?port=2222&ssh-key=" + builderKey,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := SSHClient{Hostname: "192.168.1.50", Username: tt.user, Port: tt.port, IdentityFile: tt.key}
			assertStoreURL(t, client, tt.nixURL, tt.mountSeparator)

			client.nixInfo = *lixInfo
			assertStoreURL(t, client, tt.lixURL, tt.mountSeparator)
		})
	}
}

func assertStoreURL(t *testing.T, client SSHClient, want, mountSeparator string) {
	t.Helper()

	assert.Equal(t, want, client.NixStoreURL())
	assert.Equal(t, want, client.NixStoreURLWithParams())

	if mountSeparator != "" {
		const mount = "remote-store=local?root=/mnt"
		assert.Equal(t, want+mountSeparator+mount, client.NixStoreURLWithParams(mount))
	}
}

func TestResolveIdentityFile_Empty(t *testing.T) {
	t.Parallel()

	assertResolvedIdentityFile(t, "", "")
}

func TestResolveIdentityFile_AbsolutePath(t *testing.T) {
	t.Parallel()

	assertResolvedIdentityFile(t, testIdentityFile, testIdentityFile)
}

func TestResolveIdentityFile_RelativePath(t *testing.T) {
	t.Parallel()

	const path = "keys/id_ed25519"

	absPath, err := filepath.Abs(path)
	require.NoError(t, err)
	assertResolvedIdentityFile(t, path, absPath)
}

func TestResolveIdentityFile_TildeExpansion(t *testing.T) {
	t.Parallel()

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home directory")
	}

	assertResolvedIdentityFile(t, "~/.ssh/id_ed25519", home+"/.ssh/id_ed25519")
}

func assertResolvedIdentityFile(t *testing.T, path, want string) {
	t.Helper()

	result, err := resolveIdentityFile(path)
	require.NoError(t, err)
	assert.Equal(t, want, result)
}

func TestSSHTarget_NonAlias(t *testing.T) {
	t.Parallel()

	client := SSHClient{Hostname: "192.168.1.50"}
	assert.Equal(t, "192.168.1.50", client.SSHTarget(), "non-alias should return Hostname")
}

func TestSSHTarget_Alias(t *testing.T) {
	t.Parallel()

	client := SSHClient{
		Hostname:        "10.0.0.1",
		hostnameIsAlias: true,
		alias:           "my-server",
	}

	assert.Equal(t, "my-server", client.SSHTarget(), "alias should return alias name, not resolved IP")
}

func TestSSHTarget_NoAliasSet(t *testing.T) {
	t.Parallel()

	client := SSHClient{Hostname: "my-server", hostnameIsAlias: true}
	assert.Equal(t, "my-server", client.SSHTarget(), "should fall back to Hostname when alias is empty")
}

var lixInfo = nixver.ParseNixVersion("nix (Lix, like Nix) 2.94.0")
