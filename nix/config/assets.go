// Package nixconfig provides the Nix sources for Panix configuration evaluation.
package nixconfig

import (
	_ "embed"
	"os"

	"github.com/pkg/errors"
)

const fileMode = 0o600

//go:embed eval.nix
var evaluator []byte

//go:embed schema.nix
var schema []byte

//go:embed workflow-defaults.json
var workflowDefaults string

//go:embed command-defaults.json
var commandDefaults string

// WorkflowDefaultsJSON returns the embedded workflow defaults keyed by long CLI flag name.
func WorkflowDefaultsJSON() string {
	return workflowDefaults
}

// CommandDefaultsJSON returns the embedded catalog used by the Nix projection.
func CommandDefaultsJSON() string {
	return commandDefaults
}

// Materialize writes the embedded Nix assets to a private temporary directory.
// Call cleanup after the evaluator is done.
func Materialize() (string, func(), error) {
	dir, err := os.MkdirTemp("", "panix-nix-config-")
	if err != nil {
		return "", nil, errors.Wrap(err, "create temporary Nix evaluator directory")
	}

	cleanup := func() { _ = os.RemoveAll(dir) }

	err = writeAssets(dir)
	if err != nil {
		cleanup()

		return "", nil, err
	}

	return dir, cleanup, nil
}

func writeAssets(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errors.Wrap(err, "open temporary Nix evaluator directory")
	}
	defer func() { _ = root.Close() }()

	for _, file := range []struct {
		name, label string
		data        []byte
	}{
		{"eval.nix", "evaluator", evaluator},
		{"schema.nix", "schema", schema},
		{"workflow-defaults.json", "workflow defaults", []byte(workflowDefaults)},
		{"command-defaults.json", "command defaults", []byte(commandDefaults)},
	} {
		err = root.WriteFile(file.name, file.data, fileMode)
		if err != nil {
			return errors.Wrap(err, "write embedded "+file.label)
		}
	}

	return nil
}
