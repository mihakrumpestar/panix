package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/pkg/errors"
)

const projectDriver = `{ configFile }: import <panix/eval.nix> {
		lib = import <panix-lib>;
		modules = [ (/. + configFile) ];
	}`

// projectConfig is the input from the shipped Nix schema, not a snapshot or
// a complete runtime Config. The evaluator maps named collections to sorted
// pairs for the tree's ordered maps.
type projectConfig struct {
	Flags       flags.WorkflowOptions         `json:"flags"`
	Fleet       *fleet.Fleet                  `json:"fleet"`
	OutputTypes installable.CustomOutputTypes `json:"output_types"`
}

func evaluateProject(path string) (*projectConfig, error) {
	file, err := projectFile(path)
	if err != nil {
		return nil, err
	}

	data, err := nixconfig.Evaluate(file, projectDriver)
	if err != nil {
		return nil, err //nolint:wrapcheck // The runner provides the existing path-specific diagnostic.
	}

	return decodeProject(file, data)
}

func projectFile(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return "", errors.Errorf("%q is a YAML deployment config; use a Nix file (see the Panix release notes)", path)
	}

	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.Wrapf(err, "cannot open Nix config %q (use panix init to create one)", path)
	}

	file, err = filepath.Abs(file)
	if err != nil {
		return "", errors.Wrapf(err, "cannot resolve Nix config %q", path)
	}

	info, err := os.Stat(file)
	if err != nil {
		return "", errors.Wrapf(err, "cannot stat Nix config %q", file)
	}

	if !info.Mode().IsRegular() {
		return "", errors.Errorf("Nix config %q is not a regular file", file)
	}

	return file, nil
}

func decodeProject(file string, data []byte) (*projectConfig, error) {
	if !json.Valid(data) {
		return nil, errors.Errorf("Nix evaluator returned invalid JSON for %q", file)
	}

	var result projectConfig

	err := jsonx.Decode(data, &result)
	if err != nil {
		return nil, errors.Wrapf(err, "decoding Nix config %q", file)
	}

	if result.Fleet == nil {
		return nil, errors.Errorf("Nix evaluator returned no fleet for %q", file)
	}

	return &result, nil
}
