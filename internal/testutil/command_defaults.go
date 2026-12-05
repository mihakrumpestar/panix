package testutil

import (
	"encoding/json"
	"slices"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
)

type commandDefaults struct {
	Nix   nix.NixConfig `json:"nix"`
	Rsync struct {
		Command      []string `json:"rsync_command"`
		DefaultFlags []string `json:"rsync_default_flags"`
	} `json:"rsync"`
	Generate  attributes.Generator `json:"generate"`
	Installer attributes.NixConfig `json:"installer"`
	Curl      struct {
		Command      []string `json:"curl_command"`
		DefaultFlags []string `json:"curl_default_flags"`
	} `json:"curl"`
	Kexec attributes.KexecConfig `json:"kexec"`
}

func decodeCommandDefaults() commandDefaults {
	var defaults commandDefaults

	err := json.Unmarshal([]byte(nixconfig.CommandDefaultsJSON()), &defaults)
	if err != nil {
		panic("decode fixture command defaults: " + err.Error())
	}

	return defaults
}

// NewNixConfig supplies evaluated installable command defaults without running Nix.
// Set any test-specific values on the returned config.
func NewNixConfig() *nix.NixConfig {
	defaults := decodeCommandDefaults()

	return &defaults.Nix
}

// NewMachine supplies evaluated machine command defaults and empty runtime state.
// Set any test-specific values on the returned machine.
func NewMachine() *machine.Machine {
	defaults := decodeCommandDefaults()

	defaults.Installer.CurlCommand = defaults.Curl.Command
	defaults.Installer.CurlDefaultFlags = defaults.Curl.DefaultFlags
	defaults.Kexec.CurlCommand = slices.Clone(defaults.Curl.Command)
	defaults.Kexec.CurlDefaultFlags = slices.Clone(defaults.Curl.DefaultFlags)

	return &machine.Machine{
		RsyncCommand:      defaults.Rsync.Command,
		RsyncDefaultFlags: defaults.Rsync.DefaultFlags,
		HardwareConfig:    attributes.HardwareConfig{Generate: defaults.Generate},
		Bootstrap:         attributes.Bootstrap{Nix: defaults.Installer, Kexec: defaults.Kexec},
		MetaInspect:       atomicpointer.New[machine.MetaInspect](),
		State:             atomicpointer.New[machine.State](),
	}
}
