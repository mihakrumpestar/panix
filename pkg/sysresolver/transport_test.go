package sysresolver

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

func loopbackEndpoint(t *testing.T, network string) string {
	t.Helper()

	var config net.ListenConfig

	if network == "udp" {
		packet, err := config.ListenPacket(t.Context(), network, "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = packet.Close() })

		return packet.LocalAddr().String()
	}

	listener, err := config.Listen(t.Context(), network, "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	return listener.Addr().String()
}

func TestStubResolverDial(t *testing.T) {
	t.Parallel()

	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			t.Parallel()

			stub := loopbackEndpoint(t, network)
			upstream := loopbackEndpoint(t, network)
			resolver := stubResolver(stub)
			require.NotNil(t, resolver.Dial)

			conn, err := resolver.Dial(t.Context(), network, upstream)
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })

			require.Equal(t, network, conn.RemoteAddr().Network())
			require.Equal(t, stub, conn.RemoteAddr().String())
		})
	}
}

func TestStubResolverNoFallback(t *testing.T) {
	t.Parallel()

	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			t.Parallel()

			upstream := loopbackEndpoint(t, network)
			// An invalid port fails even for UDP, without racing to reuse a closed port.
			resolver := stubResolver("127.0.0.1:65536")
			require.NotNil(t, resolver.Dial)

			conn, err := resolver.Dial(t.Context(), network, upstream)
			if conn != nil {
				_ = conn.Close()
			}

			require.Error(t, err)
			require.Nil(t, conn)
		})
	}
}
