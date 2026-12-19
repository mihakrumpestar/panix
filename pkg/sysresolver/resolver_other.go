//go:build !linux

package sysresolver

import "net"

func systemResolver() *net.Resolver {
	return nil
}
