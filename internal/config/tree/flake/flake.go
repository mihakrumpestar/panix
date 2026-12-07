package flake

import (
	"iter"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
)

type Flake struct {
	attributes.Attributes

	URL string `json:"url"`

	Installables tree.Entries[tree.Entries[*installable.Installable]] `json:"installables"`

	// Internal
	Logs *logs.Logs `json:"logs,omitempty"`
}

func (f *Flake) Init(name string, parent *attributes.Attributes) {
	f.Attributes.Init(name, parent)
	f.URL = f.ResolvedURL()
	f.Logs = logs.New()
}

// ResolvedURL handles the default and dash-prefixed path without changing Nix's reference syntax.
func (f *Flake) ResolvedURL() string {
	switch {
	case f.URL == "":
		return "."
	case strings.HasPrefix(f.URL, "-"):
		// A dash-prefixed local path must stay an operand in build commands.
		return "./" + f.URL
	}

	return f.URL
}

// AllInstallables visits installable entries with their group keys in topology order.
func (f *Flake) AllInstallables() iter.Seq2[string, tree.Entry[*installable.Installable]] {
	return func(yield func(string, tree.Entry[*installable.Installable]) bool) {
		for _, group := range f.Installables {
			for _, entry := range group.Value {
				if !yield(group.Key, entry) {
					return
				}
			}
		}
	}
}
