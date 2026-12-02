package phaseops

import (
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/pkg/errors"
)

var ErrNixMissing = errors.New("nix not found on target PATH")

const (
	nixMissingMarker = "panix:nix-not-on-path"
	nixProbeScript   = `if command -v nix >/dev/null; then exec nix --version; else printf '\n%s\n' '` + nixMissingMarker + `'; fi`
)

// ProbeNixAvailable updates MetaInspect.NixAvailable. A successful probe of a
// target without nix returns ErrNixMissing to the caller without failing the command log.
func ProbeNixAvailable(exc *executioner.Executioner, machineI *machine.Machine) error {
	var available bool

	err := exc.Exec(
		"nix check",
		"checking nix availability",
		"nix probe failed",
		[]string{"sh", "-c", nixProbeScript},
		executioner.OnSuccess(func(log *command.CommandLog) error {
			available = !hasNixMissingMarker(log.Output.String())

			return nil
		}),
		executioner.OnDryRun(func() { available = true }),
	)

	machineI.MetaInspect.Update(func(mi *machine.MetaInspect) {
		mi.NixAvailable = err == nil && available
	})

	if err != nil {
		return errors.Wrap(err, "nix availability check failed")
	}

	if !available {
		return ErrNixMissing
	}

	return nil
}

func hasNixMissingMarker(output string) bool {
	// The PTY combines stdout and stderr. Match a complete marker line, not
	// the whole output or a substring of another diagnostic.
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == nixMissingMarker {
			return true
		}
	}

	return false
}
