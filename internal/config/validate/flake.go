package validate

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/structdefault"
	"github.com/pkg/errors"
)

func validateFlakes(fleet *fleet.Fleet, timeout time.Duration) error {
	var (
		mu   sync.Mutex
		errs []string
	)

	var waitGroup sync.WaitGroup

	for _, flakePair := range fleet.Flakes.Pairs() {
		flakeURL := flakePair.Value.URL
		if flakeURL == "" {
			continue
		}

		flakeName := flakePair.Key

		waitGroup.Go(func() {
			err := checkFlakeURLExists(flakeURL, timeout)
			if err == nil {
				return
			}

			mu.Lock()

			if errors.Is(err, errProbeNegative) {
				errs = append(errs, fmt.Sprintf("  - flake URL '%s' does not exist or is unreachable (%s)", flakeName, flakeURL))
			} else {
				errs = append(errs, "  - "+err.Error())
			}

			mu.Unlock()
		})

		validateInstallablesExist(&waitGroup, &mu, &errs, flakePair.Value.Installables, flakeURL, flakeName, timeout)
	}

	waitGroup.Wait()

	if len(errs) > 0 {
		return errors.New("configuration validation errors:\n" + strings.Join(errs, "\n"))
	}

	return nil
}

// validateInstallablesExist launches goroutines to check that each installable
// exists in the given flake URL. Errors are appended to errs under mu.
func validateInstallablesExist(
	waitGroup *sync.WaitGroup,
	mu *sync.Mutex,
	errs *[]string,
	installables *atomicorderedmap.AtomicOrderedMap[string, *atomicorderedmap.AtomicOrderedMap[string, *installablepkg.Installable]],
	flakeURL, flakeName string,
	timeout time.Duration,
) {
	for _, typePair := range installables.Pairs() {
		typeKey := typePair.Key

		attrMap := typePair.Value
		if attrMap == nil {
			continue
		}

		for _, namePair := range attrMap.Pairs() {
			nameKey := namePair.Key

			installable := namePair.Value
			if installable == nil {
				continue
			}

			flakeInstallable := installablepkg.ResolveFlakeInstallable(
				installablepkg.FlakeOutputType(typeKey),
				installablepkg.AttributeName(nameKey),
				installable.Preset,
			)
			installablePath := fmt.Sprintf("%s#%s", flakeURL, flakeInstallable)

			waitGroup.Add(1)

			go func(outputName, inst string) {
				defer waitGroup.Done()

				err := checkInstallableExists(inst, timeout)
				if err != nil && errors.Is(err, errProbeNegative) {
					mu.Lock()

					*errs = append(*errs, fmt.Sprintf("  - output '%s' not found in flake '%s' (%s)", outputName, flakeName, inst))
					mu.Unlock()
				} else if err != nil {
					mu.Lock()

					*errs = append(*errs, "  - "+err.Error())
					mu.Unlock()
				}
			}(nameKey, installablePath)
		}
	}
}

func checkFlakeURLExists(url string, timeout time.Duration) error {
	output, err := runNixProbe(timeout, []string{"flake", "metadata"}, []string{"--json"}, url)
	if err != nil {
		return err
	}

	var metadata json.RawMessage

	err = json.Unmarshal(output, &metadata)
	if err != nil {
		return errors.Wrap(err, "nix flake metadata did not return JSON")
	}

	return nil
}

var errProbeNegative = errors.New("probe returned a negative answer")

func checkInstallableExists(installable string, timeout time.Duration) error {
	output, err := runNixProbe(timeout, []string{"eval"}, []string{"--apply", "x: true", "--json"}, installable)
	if err != nil {
		return err
	}

	if strings.TrimSpace(string(output)) != "true" {
		return errProbeNegative
	}

	return nil
}

// runNixProbe uses fixed commands and built-in features rather than deploy
// overrides. Probes may resolve inputs but must not write a lock file.
func runNixProbe(timeout time.Duration, subcommand, flags []string, ref string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	features := structdefault.List[nix.NixConfig]("ExperimentalFeatures")

	//nolint:gosec // Nix is fixed; its flags and operands are passed as separate arguments.
	cmd := exec.CommandContext(ctx, "nix", argv.Argv(subcommand, features, []string{"--no-write-lock-file"}, flags, []string{"--", ref})...)

	output, err := cmd.Output()
	if err == nil {
		return output, nil
	}

	// A missing executable is not an absent flake.
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return nil, errors.Wrap(err, "cannot run nix validation command")
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 127 {
		return nil, errors.Wrap(err, "nix validation command or one of its executables is missing on PATH")
	}

	return nil, errProbeNegative
}
