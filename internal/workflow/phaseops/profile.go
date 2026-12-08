package phaseops

import (
	"os"
	"path"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/pkg/errors"
)

// ResolveProfilePath prepares profile operands for generation commands. Direct
// local commands need to expand ~/ themselves; SSH and su use the target shell.
// Clean absolute paths without following symlinks, as nix-env names generation
// links from the lexically canonical profile path.
func ResolveProfilePath(mach *machine.Machine, preset installable.Preset, targetUser, profilePath string) (string, error) {
	if suffix, ok := strings.CutPrefix(profilePath, "~/"); ok && NormalizedTargetUser(preset, targetUser) == "" && mach.GetActiveSSH().IsLocal() {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.Wrap(err, "resolve home directory for profile")
		}

		profilePath = home + "/" + suffix
	}

	if path.IsAbs(profilePath) {
		return path.Clean(profilePath), nil
	}

	return profilePath, nil
}
