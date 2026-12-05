package theme

import (
	"embed"
	"path"
	"strings"
	"sync"

	"github.com/pkg/errors"
)

// DefaultName names the full built-in theme that every partial theme merges onto.
const DefaultName = "panix"

// builtinDir contains the full default panix.json and one palette record per
// other built-in theme. These files are the source of truth for built-in themes.
const builtinDir = "builtin"

//go:embed builtin/*.json
var builtinFS embed.FS

// embeddedThemes caches the parsed embedded built-in themes. Parsing and
// validation run exactly once.
var (
	embeddedThemesOnce sync.Once
	embeddedThemes     map[string]Theme
	errEmbeddedThemes  error
)

// loadEmbeddedThemes parses every embedded builtin/*.json exactly once and returns
// the name-keyed themes. The map and its theme values are shared and must not be
// mutated. Failures are cached too.
func loadEmbeddedThemes() (map[string]Theme, error) {
	embeddedThemesOnce.Do(func() {
		entries, err := builtinFS.ReadDir(builtinDir)
		if err != nil {
			errEmbeddedThemes = errors.Wrap(err, "read embedded built-in themes")

			return
		}

		themes := make(map[string]Theme, len(entries))

		for _, entry := range entries {
			name := strings.TrimSuffix(entry.Name(), ".json")

			data, readErr := builtinFS.ReadFile(path.Join(builtinDir, entry.Name()))
			if readErr != nil {
				errEmbeddedThemes = errors.Wrapf(readErr, "read embedded theme %q", name)

				return
			}

			theme, decodeErr := decodeBuiltinTheme(name, data)
			if decodeErr != nil {
				errEmbeddedThemes = errors.Wrapf(decodeErr, "decode embedded theme %q", name)

				return
			}

			theme, err = prepareTheme(theme)
			if err != nil {
				errEmbeddedThemes = errors.Wrapf(err, "validate embedded theme %q", name)

				return
			}

			themes[name] = theme
		}

		embeddedThemes = themes
	})

	return embeddedThemes, errEmbeddedThemes
}

// mustEmbeddedThemes returns the read-only built-in theme cache, panicking when
// the committed data cannot be parsed or validated.
func mustEmbeddedThemes() map[string]Theme {
	themes, err := loadEmbeddedThemes()
	if err != nil {
		panic(errors.Wrap(err, "load embedded built-in themes"))
	}

	return themes
}

// BuiltinThemeModes returns the embedded built-in theme name to terminal
// background mode ("dark" or "light"). The returned map is fresh on every call.
func BuiltinThemeModes() map[string]string {
	themes := mustEmbeddedThemes()

	modes := make(map[string]string, len(themes))
	for name, theme := range themes {
		modes[name] = theme.Mode
	}

	return modes
}

// defaultTheme returns an independent copy of the embedded full "panix" theme.
func defaultTheme() Theme {
	return embeddedDefaultTheme().clone()
}

// embeddedDefaultTheme is the read-only merge base for all partial themes.
func embeddedDefaultTheme() Theme {
	theme, ok := mustEmbeddedThemes()[DefaultName]
	if !ok {
		panic(errors.Errorf("embedded theme %q is missing", DefaultName))
	}

	return theme
}
