package ssh

import (
	"context"
	"net"
	"time"

	"github.com/mihakrumpestar/panix/pkg/sysresolver"
	"github.com/pkg/errors"
)

// ReachabilityCheck shares one timeout across name resolution, TCP and the
// first byte of the SSH banner. Never pin an address across reboot probes.
func (sC *SSHClient) ReachabilityCheck(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	address := sC.HostPortString()
	dialer := net.Dialer{Deadline: deadline, Resolver: sysresolver.New()}

	conn, err := dialer.DialContext(context.Background(), "tcp", address)
	if err != nil {
		return errors.Wrap(err, "connect")
	}
	defer func() { _ = conn.Close() }()

	// QEMU SLIRP accepts TCP connections even when the guest sshd is down.
	err = conn.SetReadDeadline(deadline)
	if err != nil {
		return errors.Wrap(err, "set SSH banner deadline")
	}

	var buf [1]byte

	_, err = conn.Read(buf[:])

	return errors.Wrapf(err, "read SSH banner from %s", address)
}
