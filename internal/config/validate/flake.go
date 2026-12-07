package validate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/redact"
	"github.com/pkg/errors"
)

func validateFlakes(fleet *fleet.Fleet, timeout time.Duration) error {
	probes := flakeProbeGroup{timeout: timeout}

	for _, entry := range fleet.Flakes {
		flakeURL := entry.Value.ResolvedURL()

		probes.goCheck(checkFlakeURLExists, flakeURL, fmt.Sprintf("flake %q", entry.Key))
		probes.checkInstallables(entry.Value, entry.Key, flakeURL)
	}

	probes.waitGroup.Wait()

	if len(probes.errs) > 0 {
		return errors.New("configuration validation errors:\n  - " + strings.Join(probes.errs, "\n  - "))
	}

	return nil
}

type flakeProbeGroup struct {
	timeout   time.Duration
	waitGroup sync.WaitGroup
	mu        sync.Mutex
	errs      []string
}

// goCheck adds topology context without repeating the possibly credential-bearing ref.
func (g *flakeProbeGroup) goCheck(check func(string, time.Duration) error, ref, subject string) {
	g.waitGroup.Go(func() {
		err := check(ref, g.timeout)
		if err == nil {
			return
		}

		g.mu.Lock()
		defer g.mu.Unlock()

		g.errs = append(g.errs, subject+": "+err.Error())
	})
}

func (g *flakeProbeGroup) checkInstallables(target *flake.Flake, flakeName, flakeURL string) {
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
		g.goCheck(checkInstallableExists, flakeURL+"#"+flakeInstallable,
			fmt.Sprintf("output %q in flake %q (%q)", entry.Key, flakeName, flakeInstallable))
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

func checkInstallableExists(installable string, timeout time.Duration) error {
	output, err := runNixProbe(timeout, []string{"eval"}, []string{"--apply", "x: true", "--json"}, installable)
	if err != nil {
		return err
	}

	if strings.TrimSpace(string(output)) != "true" {
		return errors.New("nix eval did not return true")
	}

	return nil
}

// runNixProbe uses fixed commands and built-in features rather than deploy
// overrides. Probes may resolve inputs but must not write a lock file.
func runNixProbe(timeout time.Duration, subcommand, flags []string, ref string) ([]byte, error) {
	const commandNotFoundExitCode = 127

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	features := nixconfig.NixExperimentalFeatures()

	//nolint:gosec // Nix is fixed; its flags and operands are passed as separate arguments.
	cmd := exec.CommandContext(ctx, "nix", argv.Argv(subcommand, features, []string{"--no-write-lock-file"}, flags, []string{"--", ref})...)

	cmd.Env = append(os.Environ(), "NO_COLOR=1")

	output, err := cmd.Output()
	if err == nil {
		return output, nil
	}

	operation := "nix " + strings.Join(subcommand, " ")
	if ctx.Err() != nil {
		return nil, errors.Wrapf(ctx.Err(), "%s timed out after %s", operation, timeout)
	}

	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return nil, errors.Wrap(err, "cannot run nix validation command")
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		diagnostic := nixProbeDiagnostic(exitErr.Stderr)
		exitErr.Stderr = nil

		if exitErr.ExitCode() == commandNotFoundExitCode {
			return nil, errors.Wrap(err, "nix validation command or one of its executables is missing on PATH")
		}

		if diagnostic != "" {
			return nil, errors.Wrapf(err, "%s failed: %s", operation, diagnostic)
		}
	}

	return nil, errors.Wrapf(err, "%s failed", operation)
}

var httpProbeUserinfo = regexp.MustCompile(`(?i)(https?://)[^/?#\s]+@`)

func nixProbeDiagnostic(stderr []byte) string {
	// Keep the primary Nix error, not stack traces, definition values or
	// arbitrary warnings, which can include project source or credentials.
	var diagnostic string

	for line := range strings.SplitSeq(string(stderr), "\n") {
		line = strings.TrimPrefix(line, "       ")
		if text, ok := strings.CutPrefix(line, "error:"); ok {
			message, _, hasDefinitions := strings.Cut(text, "Definition values:")
			diagnostic = strings.TrimSpace(message)

			if hasDefinitions {
				break
			}
		} else if diagnostic != "" && strings.HasPrefix(line, "Definition values:") {
			break
		}
	}

	// Keep the fetch destination visible without exposing its HTTP credentials.
	return redact.ShellString(httpProbeUserinfo.ReplaceAllString(diagnostic, `${1}***@`))
}
