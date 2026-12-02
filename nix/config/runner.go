package nixconfig

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

const evalTimeout = 30 * time.Second

// Evaluate returns the JSON result of an internal driver taking a configFile
// string and returning a result attribute. file must be the absolute,
// symlink-resolved path of the regular file to evaluate.
func Evaluate(file, driver string) ([]byte, error) {
	evalCtx, cancel := context.WithTimeout(context.Background(), evalTimeout)
	defer cancel()

	libDir, err := resolveLibraryDir(evalCtx)
	if err != nil {
		return nil, err
	}

	evalDir, cleanup, err := Materialize()
	if err != nil {
		return nil, errors.Wrap(err, "Panix Nix evaluator resources are unavailable")
	}

	defer cleanup()

	// Only allow the evaluator resources and the selected file's directory.
	// A dummy store prevents path coercions and derivations from writing to
	// the user's store. Restricted eval is not a sandbox for untrusted code.
	cmd := exec.CommandContext(evalCtx, "nix", //nolint:gosec // Fixed command, evaluated path passed as a string argument.
		"--extra-experimental-features", "nix-command flakes",
		"--store", "dummy://", "--offline",
		"eval", "--json", "--impure",
		"--option", "eval-cache", "false",
		"--option", "allow-import-from-derivation", "false",
		"--option", "allow-unsafe-native-code-during-evaluation", "false",
		"--option", "restrict-eval", "true",
		"--option", "allowed-uris", "",
		"--option", "nix-path", "",
		"-I", "panix="+evalDir,
		"-I", "panix-lib="+libDir,
		"-I", "project="+filepath.Dir(file),
		"--expr", driver, "--argstr", "configFile", file, "result",
	)

	cmd.Env = append(os.Environ(), "NIX_PATH=", "NO_COLOR=1")

	data, err := cmd.Output()
	if err != nil {
		if evalCtx.Err() != nil {
			return nil, errors.Wrapf(evalCtx.Err(), "evaluating Nix config %q", file)
		}

		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) != 0 {
			return nil, errors.Errorf("evaluating Nix config %q: %s", file, evalDiagnostic(exit.Stderr))
		}

		return nil, errors.Wrapf(err, "evaluating Nix config %q", file)
	}

	return data, nil
}

func evalDiagnostic(stderr []byte) string {
	// Cmd.Output bounds stderr. Keep the diagnostic, but omit evaluation
	// traces and the definition values that Nix can print on type errors.
	text := strings.TrimSpace(string(stderr))
	if index := strings.LastIndex(text, "\n       error:"); index >= 0 {
		text = strings.TrimSpace(text[index:])
	}

	if index := strings.Index(text, "Definition values:"); index >= 0 {
		text = strings.TrimSpace(text[:index])
	}

	return text
}
