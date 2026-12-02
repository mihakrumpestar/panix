package config

import (
	"strings"

	"github.com/pkg/errors"

	"github.com/mihakrumpestar/panix/internal/config/theme"
)

// Theme is the theme configuration: the loaded registry (built-ins plus the
// merged user themes files) and the selected theme name.
type Theme struct {
	Registry *theme.Registry
	Name     string
}

// ResolveTheme returns the resolved runtime theme for Theme.Name, built fresh
// from Theme.Registry. ok is false when the registry is missing or the name is
// unknown.
func (c *Config) ResolveTheme() (*theme.Theme, bool) {
	if c.Theme.Registry == nil {
		return nil, false
	}

	return c.Theme.Registry.Build(c.Theme.Name)
}

// resolveTheme is the single source of truth for theme resolution. It builds the registry (built-ins
// plus the merged user themes files), loads the themes file selected by
// Flags.Tui.ThemesFile (empty means implicit ./panix-themes.nix discovery) and
// validates that Flags.Tui.Theme names an existing theme. The resolved theme is
// derived on use via ResolveTheme, never stored.
func (c *Config) resolveTheme() error {
	registry := theme.NewRegistry()

	err := registry.LoadUserThemes(c.Flags.Tui.ThemesFile)
	if err != nil {
		return errors.Wrap(err, "failed to load user themes")
	}

	name := c.Flags.Tui.Theme
	if name == "" {
		return errors.New("theme name must not be empty")
	}

	if !registry.Has(name) {
		return errors.Errorf("unknown theme %q, available themes: %s", name, strings.Join(registry.Names(), ", "))
	}

	c.Theme.Name = name
	c.Theme.Registry = registry

	return nil
}

// resolveSnapshotTheme reuses normal Nix theme lookup without treating theme
// errors as replay errors. The override selects a file without changing the
// snapshot's saved flags.
func (c *Config) resolveSnapshotTheme(themesFile *string) {
	registry := theme.NewRegistry()
	name := c.Flags.Tui.Theme

	if name == "" {
		c.Theme = Theme{Registry: registry, Name: theme.DefaultName}

		return
	}

	path := c.Flags.Tui.ThemesFile
	if themesFile != nil {
		path = *themesFile
	}

	// A failed load leaves the registry unchanged, so built-in themes still work.
	_ = registry.LoadUserThemes(path)

	if !registry.Has(name) {
		name = theme.DefaultName
		registry = theme.NewRegistry()
	}

	c.Theme = Theme{Registry: registry, Name: name}
}
