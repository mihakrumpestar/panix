package sysresolver

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolvedResolver(t *testing.T) {
	t.Parallel()

	const (
		uplinkDNS = "nameserver 192.0.2.1\n"
		stubDNS   = "# systemd-resolved\nnameserver\t127.0.0.53\noptions edns0\n"
	)

	dir := t.TempDir()
	config := filepath.Join(dir, "resolv.conf")
	uplink := filepath.Join(dir, "uplink")
	stub := filepath.Join(dir, "stub")

	// A running resolved must not override an independently configured
	// resolv.conf, even if it happens to contain the same nameservers.
	require.NoError(t, os.WriteFile(config, []byte(uplinkDNS), 0o600))
	require.NoError(t, os.WriteFile(uplink, []byte(uplinkDNS), 0o600))
	require.NoError(t, os.WriteFile(stub, []byte(stubDNS), 0o600))
	require.Nil(t, resolvedResolver(config, uplink, stub))
	require.Nil(t, resolvedResolver(stub, uplink, stub))

	// Follow the extra level of symlinks used on NixOS.
	require.NoError(t, os.Remove(config))
	require.NoError(t, os.Symlink("static", config))
	require.NoError(t, os.Symlink("uplink", filepath.Join(dir, "static")))

	resolver := resolvedResolver(config, uplink, stub)
	require.NotNil(t, resolver)
	require.NotSame(t, net.DefaultResolver, resolver)
	require.True(t, resolver.PreferGo)
	require.NotNil(t, resolver.Dial)

	// A missing or explicitly disabled stub leaves ordinary DNS alone.
	require.NoError(t, os.Remove(stub))
	require.Nil(t, resolvedResolver(config, uplink, stub))
	require.NoError(t, os.Symlink("uplink", stub))
	require.Nil(t, resolvedResolver(config, uplink, stub))
}
