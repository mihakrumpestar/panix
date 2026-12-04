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

// Direct SSH passes distinct argv elements. Nix receives the shared options in
// one environment assignment, without the direct user/port/identity flags.
//
//nolint:paralleltest // all cases share the synthetic SSH cache via t.Setenv
func TestSSHOptionComposition(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	multiplex := []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(cache, "panix", "ssh", "%C"),
		"-o", "ControlPersist=60",
	}

	for _, tt := range sshOptionCases() {
		t.Run(tt.name, func(t *testing.T) {
			client := tt.client
			client.Hostname, client.Username, client.Port = "example.com", "root", 22

			shared := slices.Concat(tt.earlyOptions, multiplex, tt.hostKey)
			assert.Equal(t, slices.Concat(tt.connection, shared), client.MaybeSSHCommandArguments())
			assert.Equal(t, []string{"NIX_SSHOPTS=" + strings.Join(shared, " ")}, client.MaybeNixSSHOpts())
		})
	}
}

type sshOptionCase struct {
	name         string
	client       SSHClient
	connection   []string
	earlyOptions []string
	hostKey      []string
}

func sshOptionCases() []sshOptionCase {
	const (
		key        = "/home/user/.ssh/id_ed25519"
		knownHosts = "/tmp/panix-knownhosts-test"
	)

	direct := []string{"-l", "root", "-p", "22"}
	withKey := slices.Concat(direct, []string{"-i", key})
	acceptNew := []string{"-o", "StrictHostKeyChecking=accept-new"}
	disableStrict := []string{"-o", "UserKnownHostsFile=/dev/null", "-o", "StrictHostKeyChecking=no"}
	identitiesOnly := []string{"-o", "IdentitiesOnly=yes"}

	return []sshOptionCase{
		{"defaults", SSHClient{}, direct, nil, acceptNew},
		{"strict checking disabled", SSHClient{DisableStrictKeyChecking: true}, direct, nil, disableStrict},
		{
			"strict checking disabled with an identity",
			SSHClient{DisableStrictKeyChecking: true, IdentityFile: key},
			withKey, identitiesOnly, disableStrict,
		},
		{
			"strict checking disabled overrides known hosts",
			SSHClient{DisableStrictKeyChecking: true, KnownHostsFile: knownHosts},
			direct, nil, disableStrict,
		},
		{
			"known hosts with accept-new", SSHClient{KnownHostsFile: knownHosts}, direct, nil,
			[]string{"-o", "UserKnownHostsFile=" + knownHosts, "-o", "StrictHostKeyChecking=accept-new"},
		},
		{
			"known hosts without accept-new", SSHClient{KnownHostsFile: knownHosts, DisableAutoAddHostKey: true},
			direct, nil, []string{"-o", "UserKnownHostsFile=" + knownHosts},
		},
		{"no auto-add without known hosts", SSHClient{DisableAutoAddHostKey: true}, direct, nil, nil},
		{"identity file", SSHClient{IdentityFile: key}, withKey, identitiesOnly, acceptNew},
		{"alias omits connection options", SSHClient{hostnameIsAlias: true}, nil, nil, acceptNew},
		{"alias with identity omits identities-only", SSHClient{hostnameIsAlias: true, IdentityFile: key}, nil, nil, acceptNew},
		{
			"extra flags precede panix defaults",
			SSHClient{ExtraFlags: []string{"-o", "StrictHostKeyChecking=yes", "-v", "-o", "Compression=yes"}},
			direct, []string{"-o", "StrictHostKeyChecking=yes", "-v", "-o", "Compression=yes"}, acceptNew,
		},
		{
			"space in a value stays one direct SSH argument",
			SSHClient{KnownHostsFile: "/home/user/.ssh/known hosts"},
			direct, nil, []string{"-o", "UserKnownHostsFile=/home/user/.ssh/known hosts", "-o", "StrictHostKeyChecking=accept-new"},
		},
	}
}

func TestKnownHostsFile_IsTemporary(t *testing.T) {
	t.Parallel()

	assertion := assert.New(t)
	assertion.False(KnownHostsFile("").IsTemporary())
	assertion.False(KnownHostsFile(os.TempDir()+"/panix-knownhosts-1234").IsTemporary(),
		"a path that panix did not create must never be considered auto-owned")
	assertion.False(KnownHostsFile("/home/user/.ssh/known_hosts").IsTemporary())
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlSocketPath_PrivatePerUser(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("HOME", t.TempDir())

	client := SSHClient{Hostname: "example.com", Port: 22, Username: "root"}

	socketPath, ok := client.controlSocketPath()
	require.True(t, ok)

	dir := filepath.Dir(socketPath)

	t.Cleanup(func() {
		// The per-user directory lives in a t.TempDir and is removed with it.
		// Remove a fallback directory too if the private cache path was
		// unavailable for any reason.
		if !strings.HasPrefix(dir, cacheRoot+string(os.PathSeparator)) {
			_ = os.RemoveAll(dir)
		}
	})

	assertion := assert.New(t)
	assertion.Contains(socketPath, "%C", "control path must use OpenSSH's connection hash token")
	assertion.True(strings.HasSuffix(dir, filepath.Join("panix", "ssh")),
		"control socket must live in panix's private cache directory")
	assertion.True(strings.HasPrefix(dir, cacheRoot+string(os.PathSeparator)),
		"control socket must live under the test cache home, not the developer home")

	info, err := os.Stat(dir)
	require.NoError(t, err)
	assertion.Equal(os.FileMode(0o700), info.Mode().Perm())
}

// resetFallbackControlSocketDir gives each test a fresh fallback directory and
// restores the process-wide one afterwards.
func resetFallbackControlSocketDir(t *testing.T) {
	t.Helper()

	previous := fallbackControlSocketDir
	fallbackControlSocketDir = sync.OnceValues(createFallbackControlSocketDir)

	t.Cleanup(func() {
		fallbackControlSocketDir = previous
	})
}

// prepareUnsecurableCacheDir makes the per-user control socket directory
// impossible to create by placing a regular file where the "panix" directory
// would be.
func prepareUnsecurableCacheDir(t *testing.T) string {
	t.Helper()

	cacheRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cacheRoot, "panix"), []byte("not a directory"), 0o600))
	t.Setenv("XDG_CACHE_HOME", cacheRoot)

	return cacheRoot
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlSocketPath_FallsBackToPrivateTempDir(t *testing.T) {
	resetFallbackControlSocketDir(t)

	cacheRoot := prepareUnsecurableCacheDir(t)
	client := SSHClient{Hostname: "example.com", Port: 22, Username: "root"}

	socketPath, ok := client.controlSocketPath()
	require.True(t, ok)

	dir := filepath.Dir(socketPath)

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	assertion := assert.New(t)
	assertion.True(strings.HasSuffix(socketPath, "%C"), "fallback must keep the %C token")
	assertion.True(strings.HasPrefix(filepath.Base(dir), "panix-ssh-"),
		"fallback must use a private MkdirTemp directory")
	assertion.NotEqual(cacheRoot, dir)

	info, err := os.Stat(dir)
	require.NoError(t, err)
	assertion.Equal(os.FileMode(0o700), info.Mode().Perm(), "fallback directory must be private")
}

//nolint:paralleltest // t.Setenv forbids t.Parallel
func TestControlMasterArgs_DisabledWhenNoPrivateDirAvailable(t *testing.T) {
	resetFallbackControlSocketDir(t)

	prepareUnsecurableCacheDir(t)

	// Point TMPDIR at a missing directory so MkdirTemp fails as well.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	client := SSHClient{Hostname: "example.com", Port: 22, Username: "root"}

	assert.Empty(t, client.controlMasterArgs(), "ControlMaster must be disabled rather than using an insecure path")

	socketPath, ok := client.controlSocketPath()
	assert.False(t, ok)
	assert.Empty(t, socketPath)

	client.DisableAutoAddHostKey = true
	assert.Equal(t, []string{"NIX_SSHOPTS="}, client.MaybeNixSSHOpts())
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
			assertStoreURL(t, client, "ssh-ng://my-server", "ssh-ng://my-server?remote-store=local?root=/mnt")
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

	assertion := assert.New(t)
	assertion.Equal("ssh-ng://my-server", client.NixStoreURL(), "should use alias not resolved IP")
	assertion.Equal("10.0.0.1:22", client.HostPortString(), "HostPortString should use resolved IP")
	assertion.Equal("my-server", client.SSHTarget(), "SSHTarget should return alias")
}

func TestNixStoreURL_ExplicitHost(t *testing.T) {
	t.Parallel()

	const (
		key        = "/home/user/.ssh/id_ed25519"
		builderKey = "/home/user/.ssh/builder_key"
	)

	for _, tt := range []struct {
		name       string
		user       string
		port       uint16
		key        string
		nixURL     string
		lixURL     string
		mountedNix string
		mountedLix string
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
			name: "identity file", user: SSHDefaultUsername, port: SSHDefaultPort, key: key,
			nixURL:     "ssh-ng://root@192.168.1.50:22?ssh-key=" + key,
			lixURL:     "ssh-ng://root@192.168.1.50?port=22&ssh-key=" + key,
			mountedNix: "ssh-ng://root@192.168.1.50:22?ssh-key=" + key + "&remote-store=local?root=/mnt",
			mountedLix: "ssh-ng://root@192.168.1.50?port=22&ssh-key=" + key + "&remote-store=local?root=/mnt",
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
			assertStoreURL(t, client, tt.nixURL, tt.mountedNix)

			client.nixInfo = *lixInfo
			assertStoreURL(t, client, tt.lixURL, tt.mountedLix)
		})
	}
}

func assertStoreURL(t *testing.T, client SSHClient, want, mounted string) {
	t.Helper()

	assert.Equal(t, want, client.NixStoreURL())
	assert.Equal(t, want, client.NixStoreURLWithParams())

	if mounted != "" {
		assert.Equal(t, mounted, client.NixStoreURLWithParams("remote-store=local?root=/mnt"))
	}
}

func TestResolveIdentityFile_Empty(t *testing.T) {
	t.Parallel()

	result, err := resolveIdentityFile("")
	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestResolveIdentityFile_AbsolutePath(t *testing.T) {
	t.Parallel()

	result, err := resolveIdentityFile("/home/user/.ssh/id_ed25519")
	require.NoError(t, err)
	assert.Equal(t, "/home/user/.ssh/id_ed25519", result)
}

func TestResolveIdentityFile_TildeExpansion(t *testing.T) {
	t.Parallel()

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home directory")
	}

	assertion := assert.New(t)
	result, err := resolveIdentityFile("~/.ssh/id_ed25519")
	require.NoError(t, err)
	assertion.Equal(home+"/.ssh/id_ed25519", result)
}

func TestSSHTarget_NonAlias(t *testing.T) {
	t.Parallel()

	client := SSHClient{
		Hostname: "192.168.1.50",
	}

	assertion := assert.New(t)
	assertion.Equal("192.168.1.50", client.SSHTarget(), "non-alias should return Hostname")
}

func TestSSHTarget_Alias(t *testing.T) {
	t.Parallel()

	client := SSHClient{
		Hostname:        "10.0.0.1",
		hostnameIsAlias: true,
		alias:           "my-server",
	}

	assertion := assert.New(t)
	assertion.Equal("my-server", client.SSHTarget(), "alias should return alias name, not resolved IP")
}

func TestSSHTarget_NoAliasSet(t *testing.T) {
	t.Parallel()

	client := SSHClient{
		Hostname:        "my-server",
		hostnameIsAlias: true,
	}

	assertion := assert.New(t)
	assertion.Equal("my-server", client.SSHTarget(), "should fall back to Hostname when alias is empty")
}

var lixInfo = nixver.ParseNixVersion("nix (Lix, like Nix) 2.94.0")
