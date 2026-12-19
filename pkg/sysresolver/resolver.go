// Package sysresolver selects a DNS resolver for outgoing connections without
// changing net.DefaultResolver or requiring cgo.
package sysresolver

import (
	"context"
	"net"
)

// New returns a resolver for net.Dialer, or nil to keep Go's default.
// On Linux it restores split DNS when resolv.conf lists systemd-resolved's
// uplinks instead of its local stub. It does not emulate libc NSS modules.
func New() *net.Resolver {
	return systemResolver()
}

func stubResolver(address string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		// Redirect every attempt, including TCP retries. Never retry a
		// private name against the upstream server supplied by Go.
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer

			return dialer.DialContext(ctx, network, address) //nolint:wrapcheck // Preserve the dialer's network error for net.Resolver.
		},
	}
}
