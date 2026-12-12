package flake

import (
	"iter"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
)

type Flake struct {
	attributes.Attributes

	URL string `json:"url"`

	Installables *atomicorderedmap.Dict[*installable.Outputs] `json:"installables"`

	// Internal
	Logs *logs.Logs `json:"logs,omitzero"`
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
// The maps being traversed are read-locked while yielding. Do not call their methods inside the loop.
func (f *Flake) AllInstallables() iter.Seq2[string, atomicorderedmap.Pair[string, *installable.Installable]] {
	return func(yield func(string, atomicorderedmap.Pair[string, *installable.Installable]) bool) {
		for groupKey, outputs := range f.Installables.All {
			for outputKey, output := range outputs.All {
				entry := atomicorderedmap.Pair[string, *installable.Installable]{Key: outputKey, Value: output}
				if !yield(groupKey, entry) {
					return
				}
			}
		}
	}
}
