package theme

import (
	"encoding/json/jsontext"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"

	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/jsonx"
)

const (
	// ThemesFileName is the implicit Nix themes file in the working directory
	// and under panix in the user config directory.
	ThemesFileName = "panix-themes.nix"
	themesDriver   = `{ configFile }:
		let value = import (/. + configFile); in {
			result = if builtins.isFunction value
				then value { lib = import <panix-lib>; }
				else value;
		}`
)

// resolveThemesFiles returns local and global paths in that order. An explicit
// path replaces the local slot and is relative to the invocation directory.
// Unavailable configuration directories disable only the implicit file in them.
func resolveThemesFiles(explicitPath string) (string, string, error) {
	var workDir string

	if explicitPath == "" || !filepath.IsAbs(explicitPath) {
		var err error

		workDir, err = os.Getwd()
		if err != nil && explicitPath != "" {
			return "", "", errors.Wrapf(err, "resolve themes file %q relative to working directory", explicitPath)
		}
	}

	configDir, _ := os.UserConfigDir()

	return resolveThemeSlots(workDir, configDir, explicitPath)
}

func resolveThemeSlots(workDir, configDir, explicitPath string) (string, string, error) {
	local := explicitPath
	if local != "" {
		if !isRegularFile(local) {
			return "", "", errors.Errorf("themes file %q does not exist or is not a regular file", local)
		}
	} else {
		var err error

		local, err = findImplicitThemesFile(workDir)
		if err != nil {
			return "", "", err
		}
	}

	if configDir == "" {
		return local, "", nil
	}

	global, err := findImplicitThemesFile(filepath.Join(configDir, "panix"))
	if err != nil {
		return "", "", err
	}

	return local, global, nil
}

func findImplicitThemesFile(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}

	path := filepath.Join(dir, ThemesFileName)
	if isRegularFile(path) {
		return path, nil
	}

	for _, name := range []string{"panix-themes.yml", "panix-themes.yaml"} {
		legacyPath := filepath.Join(dir, name)
		if isRegularFile(legacyPath) {
			return "", migrateThemesFileError(legacyPath)
		}
	}

	return "", nil
}

func migrateThemesFileError(path string) error {
	return errors.Errorf("%q is a YAML themes file; use a Nix themes file such as %s (see the Panix release notes)", path, ThemesFileName)
}

func isYAMLPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return true
	default:
		return false
	}
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}

func evaluateThemesFile(path string) (map[string]Theme, error) {
	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot open Nix themes file %q", path)
	}

	file, err = filepath.Abs(file)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot resolve Nix themes file %q", path)
	}

	if !isRegularFile(file) {
		return nil, errors.Errorf("Nix themes file %q is not a regular file", path)
	}

	data, err := nixconfig.Evaluate(file, themesDriver)
	if err != nil {
		return nil, errors.Wrapf(err, "themes file %q", path)
	}

	return decodeNixThemes(path, data)
}

func decodeNixThemes(path string, data []byte) (map[string]Theme, error) {
	if !jsontext.Value(data).IsValid() {
		return nil, errors.Errorf("Nix evaluator returned invalid JSON for themes file %q", path)
	}

	var file struct {
		Themes map[string]jsontext.Value `json:"themes"`
	}

	err := jsonx.Decode(data, &file)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to decode themes file %q", path)
	}

	if file.Themes == nil {
		return nil, errors.Errorf("themes file %q has no themes (expected a top level %q attrset)", path, "themes")
	}

	themes := make(map[string]Theme, len(file.Themes))

	for _, name := range slices.Sorted(maps.Keys(file.Themes)) {
		var raw *Theme

		decodeErr := jsonx.Decode(file.Themes[name], &raw)
		if decodeErr != nil {
			return nil, errors.Wrapf(decodeErr, "themes file %q: theme %q", path, name)
		}

		if raw == nil {
			return nil, errors.Errorf("themes file %q: theme %q: expected a theme attrset, not null", path, name)
		}

		theme, prepareErr := prepareTheme(*raw)
		if prepareErr != nil {
			return nil, errors.Wrapf(prepareErr, "themes file %q: theme %q", path, name)
		}

		themes[name] = theme
	}

	return themes, nil
}
