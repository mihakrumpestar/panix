package nixver

import (
	"fmt"
	"strings"
)

// ParseNixVersion parses the output of "nix --version" into Info.
//
// Expected formats:
//
//	nix (Nix) 2.34.0              -> Nix, 2.34.0
//	nix (Lix, like Nix) 2.94.0    -> Lix, 2.94.0
//	nix (Lix, like Nix) 2.90-beta.0 -> Lix, 2.90.0
func ParseNixVersion(input string) *Info {
	input = strings.TrimSpace(input)
	major, minor, patch := parseSemver(input)

	return &Info{
		raw:    input,
		flavor: detectFlavor(input),
		major:  major,
		minor:  minor,
		patch:  patch,
	}
}

func detectFlavor(s string) Flavor {
	open, closeParen := strings.Index(s, "("), strings.Index(s, ")")
	if open >= 0 && closeParen > open && strings.Contains(s[open+1:closeParen], "Lix") {
		return FlavorLix
	}

	return FlavorNix
}

func parseSemver(s string) (int, int, int) {
	var major, minor, patch int

	ver, _, _ := strings.Cut(lastField(s), "-")
	_, _ = fmt.Sscanf(ver, "%d.%d.%d", &major, &minor, &patch)

	return major, minor, patch
}

func lastField(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}

	return fields[len(fields)-1]
}
