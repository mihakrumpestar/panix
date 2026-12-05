package commands_standalone

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/pkg/errors"
)

const evalDrvPath = `drv: if builtins.isAttrs drv && (drv.type or null) == "derivation" then drv.drvPath else throw "expected a derivation"`

type ClosureEvalCmd struct {
	OutputFlag
	flags.ConfigFlags
	flags.TargetFlags
}

type closureEvalResult struct {
	Installable string `json:"installable"`
	DrvPath     string `json:"drv_path"`
}

func (c *ClosureEvalCmd) Run(ctx *kong.Context) error {
	refs, timeout, err := config.LoadEvalTargets(flags.NewArgs(ctx))
	if err != nil {
		return errors.Wrap(err, "evaluation failed")
	}

	// Saved flake settings can override CLI settings even when automatic
	// acceptance is disabled. Evaluate without accessing those settings.
	dataHome, err := os.MkdirTemp("", "panix-eval-")
	if err != nil {
		return errors.Wrap(err, "create private data directory for closure evaluation")
	}

	defer func() { _ = os.RemoveAll(dataHome) }()

	report := make([]closureEvalResult, 0, len(refs))
	for _, ref := range refs {
		drvPath, evalErr := evaluateClosure(ref, timeout, dataHome)
		if evalErr != nil {
			return evalErr
		}

		report = append(report, closureEvalResult{Installable: ref, DrvPath: drvPath})
	}

	return writeEvalReport(c.Output, report)
}

func evaluateClosure(ref string, timeout time.Duration, dataHome string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := argv.Argv([]string{"eval"}, nixconfig.NixExperimentalFeatures(), []string{
		"--no-write-lock-file",
		"--option", "accept-flake-config", "false",
		"--option", "allow-import-from-derivation", "false",
		"--option", "eval-cache", "false",
		"--raw", "--apply", evalDrvPath, "--", ref,
	})

	// Stdin stays unset so Nix never reads from the terminal.
	//nolint:gosec // The command is fixed and the flake reference is a separate operand.
	cmd := exec.CommandContext(ctx, "nix", args...)

	cmd.Env = append(os.Environ(), "NIX_DATA_HOME="+dataHome, "XDG_DATA_HOME="+dataHome)

	output, err := cmd.Output()
	if err == nil {
		return string(output), nil
	}

	if ctx.Err() != nil {
		return "", errors.Wrapf(ctx.Err(), "evaluating closure %q timed out after %s", ref, timeout)
	}

	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if diagnostic := strings.TrimSpace(string(exit.Stderr)); diagnostic != "" {
			return "", errors.Errorf("evaluating closure %q: %s", ref, diagnostic)
		}
	}

	return "", errors.Wrapf(err, "evaluating closure %q", ref)
}
