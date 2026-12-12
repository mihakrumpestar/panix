package config

import (
	"encoding/json/jsontext"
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

// projectConfig is the selected project from the shipped Nix schema, before
// run options and workflow state are initialized.
type projectConfig struct {
	Flags       flags.WorkflowOptions         `json:"flags"`
	Fleet       *fleet.Fleet                  `json:"fleet"`
	OutputTypes installable.CustomOutputTypes `json:"outputTypes"`
}

func evaluateProject(path string, tagOverride []string) (*projectConfig, error) {
	file, err := projectFile(path)
	if err != nil {
		return nil, err
	}

	data, err := nixconfig.EvaluateProject(file, tagOverride, installable.KnownOutputTypeNames())
	if err != nil {
		return nil, err //nolint:wrapcheck // The runner provides the existing path-specific diagnostic.
	}

	project, err := decodeProject(file, data)
	if err != nil {
		return nil, err
	}

	err = project.validateFlakeAttrKeys()
	if err != nil {
		return nil, err
	}

	return project, nil
}

// Both closure evaluation and deployment load this selected project before
// running any target commands, even when optional flake preflight is disabled.
func (p *projectConfig) validateFlakeAttrKeys() error {
	for name, target := range p.Fleet.Flakes.All {
		for typeKey, output := range target.AllInstallables() {
			typ := installable.FlakeOutputType(typeKey)
			preset := typ.ResolvePreset(p.OutputTypes)

			err := installable.ValidateFlakeAttrKeys(typ, installable.AttributeName(output.Key), preset)
			if err != nil {
				return errors.Wrapf(err, "flake %q, output type %q", name, typeKey)
			}
		}
	}

	return nil
}

func projectFile(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return "", yamlProjectError(path)
	}

	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && filepath.Base(path) == "panix.nix" {
			if legacy := findLegacyProject(filepath.Dir(path)); legacy != "" {
				return "", errors.Wrapf(yamlProjectError(legacy), "Nix config %q is missing", path)
			}
		}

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

func findLegacyProject(dir string) string {
	for _, name := range []string{"panix.yml", "panix.yaml"} {
		path := filepath.Join(dir, name)

		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path
		}
	}

	return ""
}

func yamlProjectError(path string) error {
	return errors.Errorf("%q is a legacy YAML deployment config; migrate it to Nix (see the Panix release notes)", path)
}

func decodeProject(file string, data []byte) (*projectConfig, error) {
	if !jsontext.Value(data).IsValid() {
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
