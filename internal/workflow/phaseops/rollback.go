package phaseops

import (
	"fmt"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/pkg/errors"
)

// RollbackActivationMode returns the preset's default activation mode, or an
// empty string when unset: no mode argument is then passed to the activation
// script.
func RollbackActivationMode(preset installable.Preset) string {
	return preset.ActivationDefaultMode
}

// ActivateGeneration rolls back without deploy hooks. It returns the resolution
// error followed by the activation error, which callers report separately.
func ActivateGeneration(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	targetUser string,
	generation uint,
	nixCfg *nix.NixConfig,
) (error, error) {
	closure, err := FindGenerationClosure(exc, mach, preset, targetUser, preset.ProfilePath, generation)
	if err != nil {
		return err, nil
	}

	return nil, Activate(exc, mach, preset, closure, RollbackActivationMode(preset), targetUser, nixCfg)
}

// FindGenerationClosure resolves a generation link's closure path via readlink,
// wrapped as the installable's target user via WrapAsTargetUser.
func FindGenerationClosure(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	targetUser string,
	profilePath string,
	generation uint,
) (string, error) {
	profilePath, err := ResolveProfilePath(mach, preset, targetUser, profilePath)
	if err != nil {
		return "", err
	}

	var closurePath string

	generationLink := fmt.Sprintf("%s-%d-link", profilePath, generation)

	err = exc.Exec(
		"find generation closure",
		"finding generation closure path",
		"failed to find generation closure",
		WrapAsTargetUser(mach, preset, targetUser, []string{"readlink", generationLink}),
		CaptureResult(&closurePath, "/nix/store/dry-run-closure", func(log *command.CommandLog) (string, error) {
			resolved := strings.TrimSpace(log.Output.String())
			if resolved == "" {
				return "", errors.New("generation closure path is empty")
			}

			return resolved, nil
		}),
	)
	if err != nil {
		return "", err //nolint:wrapcheck // error is pre-annotated with statusIfFailed
	}

	return closurePath, nil
}
