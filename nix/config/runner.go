package nixconfig

import (
	"context"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

const evalTimeout = 30 * time.Second

const projectDriver = `{ configFile, projectArgsJSON }: import <panix/eval.nix> {
		lib = import <panix-lib>;
		modules = [ (/. + configFile) ];
		inherit (builtins.fromJSON projectArgsJSON) tagOverride builtinOutputTypes;
	}`

// Both --json and builtins.toJSON coerce sets with outPath or __toString.
// Walk the containers ourselves so those names stay ordinary keys. Nix
// still handles JSON escaping for every key and scalar value.
const literalJSON = `let
	inherit (builtins) attrNames concatStringsSep isAttrs isList toJSON;
	encode = value:
		if isAttrs value then
			let member = name: toJSON name + ":" + encode value.${name};
			in "{" + concatStringsSep "," (map member (attrNames value)) + "}"
		else if isList value then
			"[" + concatStringsSep "," (map encode value) + "]"
		else toJSON value;
in encode`

// Evaluate returns the JSON result of an internal driver taking a configFile
// string and returning a result attribute. file must be the absolute,
// symlink-resolved path of the regular file to evaluate.
func Evaluate(file, driver string) ([]byte, error) {
	return evaluate(file, driver)
}

// EvaluateProject evaluates the project at file under the same restrictions as
// Evaluate. A nil tag override uses saved tags; an empty list selects all enabled targets.
func EvaluateProject(file string, tagOverride, builtinOutputTypes []string) ([]byte, error) {
	data, err := json.Marshal(struct {
		TagOverride        []string `json:"tagOverride"`
		BuiltinOutputTypes []string `json:"builtinOutputTypes"`
	}{TagOverride: tagOverride, BuiltinOutputTypes: builtinOutputTypes}, json.FormatNilSliceAsNull(true))
	if err != nil {
		return nil, errors.Wrap(err, "encode project evaluator arguments")
	}

	return evaluate(file, projectDriver, "--argstr", "projectArgsJSON", string(data))
}

func evaluate(file, driver string, driverArgs ...string) ([]byte, error) {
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
	args := append(NixExperimentalFeatures(),
		"--store", "dummy://", "--offline",
		"eval", "--raw", "--apply", literalJSON, "--impure",
		"--option", "eval-cache", "false",
		"--option", "allow-import-from-derivation", "false",
		"--option", "allow-unsafe-native-code-during-evaluation", "false",
		"--option", "restrict-eval", "true",
		"--option", "allowed-uris", "",
		"--option", "nix-path", "",
		"-I", "panix="+evalDir,
		"-I", "panix-lib="+libDir,
		"-I", "project="+filepath.Dir(file),
		"--expr", driver, "--argstr", "configFile", file,
	)
	args = append(args, driverArgs...)
	cmd := exec.CommandContext(evalCtx, "nix", append(args, "result")...) //nolint:gosec // Fixed command, driver arguments passed as data.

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
