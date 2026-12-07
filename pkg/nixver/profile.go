package nixver

import (
	"regexp"
	"strings"
)

const profileVersionNumber = `\d+\.\d+(?:\.\d+)?(?:(?:pre|[+-])[\w.+-]+)?`

var profileVersionLine = regexp.MustCompile(
	`^nix \((?:Nix|Lix(?:, like Nix)?|Determinate Nix (` + profileVersionNumber + `))\) ` + profileVersionNumber + `$`,
)

// ProfileInstallSubcommand returns the native package installation verb from
// nix --version output, or an empty string if no recognized version is found.
func ProfileInstallSubcommand(output string) string {
	const (
		upstreamAddMinor    = 30
		determinateAddMajor = 3
		determinateAddMinor = 3
	)

	// A PTY combines stdout with warnings and login shell diagnostics.
	for line := range strings.SplitSeq(output, "\n") {
		match := profileVersionLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}

		version, addMajor, addMinor := line, 2, upstreamAddMinor

		// Determinate reports its own release in the label before the upstream version.
		if match[1] != "" {
			version, addMajor, addMinor = match[1], determinateAddMajor, determinateAddMinor
		}

		info := ParseNixVersion(version)
		if !info.hasKnownMajorMinor() {
			continue
		}

		if info.flavor == FlavorNix && info.atLeastMajorMinor(addMajor, addMinor) {
			return "add"
		}

		return "install"
	}

	return ""
}
