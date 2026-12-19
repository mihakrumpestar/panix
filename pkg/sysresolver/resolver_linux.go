package sysresolver

import (
	"net"
	"os"
	"strings"
)

const resolvedStub = "127.0.0.53"

func systemResolver() *net.Resolver {
	return resolvedResolver("/etc/resolv.conf", "/run/systemd/resolve/resolv.conf", "/run/systemd/resolve/stub-resolv.conf")
}

func resolvedResolver(config, uplink, stub string) *net.Resolver {
	// Follow chains such as /etc/resolv.conf -> /etc/static/resolv.conf on
	// NixOS. Don't override an unrelated resolver just because resolved runs.
	current, err := os.Stat(config)
	if err != nil {
		return nil
	}

	managed, err := os.Stat(uplink)
	if err != nil || !os.SameFile(current, managed) {
		return nil
	}

	// When DNSStubListener is disabled, resolved links the stub file to the
	// uplink file. Only opt in if resolved advertises its local listener.
	data, err := os.ReadFile(stub) // #nosec G304 -- fixed systemd-resolved configuration path.
	if err != nil {
		return nil
	}

	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" && fields[1] == resolvedStub {
			return stubResolver(resolvedStub + ":53")
		}
	}

	return nil
}
