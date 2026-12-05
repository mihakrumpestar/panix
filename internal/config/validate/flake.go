package validate

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/pkg/errors"
)

func validateFlakes(fleet *fleet.Fleet, timeout time.Duration) error {
	probes := flakeProbeGroup{timeout: timeout}

	for _, entry := range fleet.Flakes {
		flakeURL := entry.Value.URL
		if flakeURL == "" {
			continue
		}

		flakeName := entry.Key

		probes.goCheck(checkFlakeURLExists, flakeURL, func() string {
			return fmt.Sprintf("flake URL '%s' does not exist or is unreachable (%s)", flakeName, flakeURL)
		})

		probes.checkInstallables(entry.Value, flakeName)
	}

	probes.waitGroup.Wait()

	if len(probes.errs) > 0 {
		return errors.New("configuration validation errors:\n" + strings.Join(probes.errs, "\n"))
	}

	return nil
}

type flakeProbeGroup struct {
	timeout   time.Duration
	waitGroup sync.WaitGroup
	mu        sync.Mutex
	errs      []string
}

// goCheck runs one probe concurrently and collects failures. A negative probe
// uses the check's absence diagnostic; infrastructure errors keep their text.
func (g *flakeProbeGroup) goCheck(check func(string, time.Duration) error, ref string, absent func() string) {
	g.waitGroup.Go(func() {
		err := check(ref, g.timeout)
		if err == nil {
			return
		}

		g.mu.Lock()
		defer g.mu.Unlock()

		message := err.Error()
		if errors.Is(err, errProbeNegative) {
			message = absent()
		}

		g.errs = append(g.errs, "  - "+message)
	})
}

func (g *flakeProbeGroup) checkInstallables(target *flake.Flake, flakeName string) {
	for typeKey, entry := range target.AllInstallables() {
		installable := entry.Value
		if installable == nil {
			continue
		}

		flakeInstallable := installablepkg.ResolveFlakeInstallable(
			installablepkg.FlakeOutputType(typeKey),
			installablepkg.AttributeName(entry.Key),
			installable.Preset,
		)
		installablePath := fmt.Sprintf("%s#%s", target.URL, flakeInstallable)

		g.goCheck(checkInstallableExists, installablePath, func() string {
			return fmt.Sprintf("output '%s' not found in flake '%s' (%s)", entry.Key, flakeName, installablePath)
		})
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

	features := nixconfig.NixExperimentalFeatures()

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
