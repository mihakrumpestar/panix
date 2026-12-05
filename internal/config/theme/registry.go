package theme

import (
	"maps"
	"slices"

	"github.com/pkg/errors"
)

// SourceBuiltin is the Registry.Source label for built-in themes.
const SourceBuiltin = "builtin"

// Registry resolves theme names to Themes. It holds the built-in themes plus
// optional user themes loaded from the local and global panix-themes.nix files
// (merged, local wins field by field). A user theme with the same name shadows the
// built-in one; built-ins remain available under their other names.
type Registry struct {
	entries map[string]registryEntry
}

type registryEntry struct {
	theme  Theme
	source string
}

// NewRegistry returns a registry preloaded with the built-in themes. User themes
// are added via LoadUserThemes.
func NewRegistry() *Registry {
	builtins := builtinThemes()
	registry := &Registry{entries: make(map[string]registryEntry, len(builtins))}

	for name, theme := range builtins {
		registry.entries[name] = registryEntry{theme: theme, source: SourceBuiltin}
	}

	return registry
}

// LoadUserThemes loads and validates Nix themes. If set, explicitPath replaces
// only the implicit local file. Any problem with either file is a config error.
func (r *Registry) LoadUserThemes(explicitPath string) error {
	if isYAMLPath(explicitPath) {
		return migrateThemesFileError(explicitPath)
	}

	local, global, err := resolveThemesFiles(explicitPath)
	if err != nil {
		return errors.Wrap(err, "themes file lookup")
	}

	return r.loadThemesFiles(local, global)
}

// Names returns all theme names (built-in and user), sorted. A user theme
// shadowing a built-in appears once.
func (r *Registry) Names() []string {
	return slices.Sorted(maps.Keys(r.entries))
}

// Has reports whether name is a known theme (built-in or user) without resolving
// it. It is the cheap existence check for callers that only validate a name.
func (r *Registry) Has(name string) bool {
	_, ok := r.entries[name]

	return ok
}

// Build resolves name into a fresh *Theme. Partial themes are merged onto
// defaultTheme first, so only their set fields differ from the default look. The
// merged value is deep-copied so it never aliases the registry. ok is false when
// the name is unknown.
func (r *Registry) Build(name string) (*Theme, bool) {
	entry, ok := r.entries[name]
	if !ok {
		return nil, false
	}

	merged := defaultTheme().Merge(entry.theme).clone()

	return &merged, true
}

// Source returns the provenance of a theme for display: SourceBuiltin, the local
// user themes file path when that file defines the name (even partially, the
// highest precedence contributor), or the global path otherwise. Empty string for
// unknown names.
func (r *Registry) Source(name string) string {
	entry, ok := r.entries[name]
	if !ok {
		return ""
	}

	return entry.source
}

// loadThemesFiles loads both slots before changing the registry. Local entries
// override global ones field by field (see Theme.Merge) and retain the local path
// as their provenance. A user theme shadows a built-in of the same name.
func (r *Registry) loadThemesFiles(localPath, globalPath string) error {
	globalThemes, err := readThemeSlot(globalPath)
	if err != nil {
		return err
	}

	localThemes, err := readThemeSlot(localPath)
	if err != nil {
		return err
	}

	for name, theme := range globalThemes {
		r.entries[name] = registryEntry{theme: theme, source: globalPath}
	}

	for name, localTheme := range localThemes {
		r.entries[name] = registryEntry{theme: globalThemes[name].Merge(localTheme), source: localPath}
	}

	return nil
}

func readThemeSlot(path string) (map[string]Theme, error) {
	if path == "" {
		return map[string]Theme{}, nil
	}

	return evaluateThemesFile(path)
}
