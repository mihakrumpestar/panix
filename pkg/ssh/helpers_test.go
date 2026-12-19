package ssh

import (
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func probeServer(t *testing.T, banner string) uint16 {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}

		if banner != "" {
			_, _ = conn.Write([]byte(banner))
		} else {
			<-t.Context().Done()
		}

		_ = conn.Close()
	}()

	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return addr.AddrPort().Port()
}

func TestReachabilityCheckHostname(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	client := SSHClient{Hostname: "localhost", Port: probeServer(t, "S")}
	require.NoError(t, client.ReachabilityCheck(time.Second))
	require.Equal(t, "localhost", client.Hostname)
}

func TestReachabilityCheckSilentPort(t *testing.T) {
	t.Parallel()

	client := SSHClient{Hostname: "127.0.0.1", Port: probeServer(t, "")}
	err := client.ReachabilityCheck(250 * time.Millisecond)
	require.ErrorContains(t, err, "read SSH banner")
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
}
