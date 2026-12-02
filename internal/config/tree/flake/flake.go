package flake

import (
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
)

//nolint:lll
type Flake struct {
	attributes.Attributes

	Disabled     bool                                                                                                             `json:"disabled,omitempty" desc:"Disable this flake"`
	URL          string                                                                                                           `json:"url" validate:"omitempty,uri|dir" default:"." desc:"Flake path (eg. './dir') or url (eg. 'path:...', 'ssh:...', 'github:...'), reference https://nix.dev/manual/nix/2.33/command-ref/new-cli/nix3-flake.html#url-like-syntax"`
	Installables *atomicorderedmap.AtomicOrderedMap[string, *atomicorderedmap.AtomicOrderedMap[string, *installable.Installable]] `json:"installables" validate:"required" desc:"Installables (e.g. nixosConfigurations, homeConfigurations)"`

	// Internal
	Logs *logs.Logs `json:"logs,omitempty"`
}

func (f *Flake) Init(name string, parent *attributes.Attributes) {
	f.Attributes.Init(name, parent)

	if f.URL == "" {
		f.URL = "."
	} else if strings.HasPrefix(f.URL, "-") {
		// A dash-prefixed local path must stay an operand in build commands.
		f.URL = "./" + f.URL
	}

	f.Logs = logs.New()
}
