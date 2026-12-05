package attributes

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/stretchr/testify/assert"
)

func TestInitDerivesIdentityFromTopology(t *testing.T) {
	t.Parallel()

	var root, flake, installable, machine Attributes
	root.Init("", nil)
	flake.Init("lab", &root)
	installable.Init("config", &flake, "nixosConfigurations")
	machine.Init("box", &installable)

	assert.Empty(t, root.Xpath.String())
	assert.Equal(t, "lab", flake.Xpath.String(), "initializing children must not change the parent path")
	assert.Equal(t, "box", machine.Name.String())
	assert.Equal(t, "lab/nixosConfigurations/config/box", machine.Xpath.String())
	assert.Equal(t, "lab/nixosConfigurations/config/box/inspect", machine.PhaseXpaths[phase.Inspect].String())
}

func TestNixConfigGetURL(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "https://install.determinate.systems/nix", NixConfig{}.GetURL())
	assert.Equal(t, "https://example.com/installer", NixConfig{URL: "https://example.com/installer"}.GetURL())
}
