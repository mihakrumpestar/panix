package nix

import (
	"maps"
	"sort"
)

type NixConfig struct {
	// Default flags replace the built-in base flags for each command when set.
	// The lists carrying a value panix computes at run time (copy, nixos-install,
	// profile add, both nix-env lists) may reference it as $PANIX_* (see
	// runtimevars); the other lists are passed through verbatim. Keep explicit
	// empty lists in resolved JSON, omitting only nil.
	ExperimentalFeatures              []string `json:"experimentalFeatures,omitzero"`
	BuildDefaultFlags                 []string `json:"buildDefaultFlags,omitzero"`
	CopyDefaultFlags                  []string `json:"copyDefaultFlags,omitzero"`
	NixosInstallDefaultFlags          []string `json:"nixosInstallDefaultFlags,omitzero"`
	ProfileAddDefaultFlags            []string `json:"profileAddDefaultFlags,omitzero"`
	NixEnvListGenerationsDefaultFlags []string `json:"nixEnvListGenerationsDefaultFlags,omitzero"`
	NixEnvSetDefaultFlags             []string `json:"nixEnvSetDefaultFlags,omitzero"`

	// Command prefixes replace the executable and nix subcommand a step runs, so
	// it can be delegated (e.g. 'nom build'); panix appends its flags after them.
	// Leave unset for the built-in prefix.
	BuildCommand        []string `json:"buildCommand,omitempty"`
	CopyCommand         []string `json:"copyCommand,omitempty"`
	NixosInstallCommand []string `json:"nixosInstallCommand,omitempty"`
	NixEnvCommand       []string `json:"nixEnvCommand,omitempty"`
	ProfileAddCommand   []string `json:"profileAddCommand,omitempty"`

	// Extra flags are appended after the default flags for each command.
	ExtraFlags        []string `json:"extraFlags,omitempty"`
	BuildFlags        []string `json:"buildFlags,omitempty"`
	CopyFlags         []string `json:"copyFlags,omitempty"`
	NixosInstallFlags []string `json:"nixosInstallFlags,omitempty"`

	// Env sets environment variables for all nix commands. Some nix settings
	// are only available via env vars (e.g. NIX_USER_CONF_FILES, NIX_CONF_DIR,
	// NIX_DAEMON_SOCKET_PATH, NIX_STORE_DIR). Command-specific env fields
	// (buildEnv, copyEnv, nixosInstallEnv, profileAddEnv) are merged
	// on top of these, with specific keys overriding global ones.
	Env map[string]string `json:"env,omitempty"`

	// Command-specific env vars are merged on top of the global env field.
	// Keys in the specific map override the same keys in the global env.
	BuildEnv        map[string]string `json:"buildEnv,omitempty"`
	CopyEnv         map[string]string `json:"copyEnv,omitempty"`
	NixosInstallEnv map[string]string `json:"nixosInstallEnv,omitempty"`
	ProfileAddEnv   map[string]string `json:"profileAddEnv,omitempty"`
}

// GetBuildEnv returns env vars for `nix build`: the global env merged with
// build-specific env (specific keys override global). Returns KEY=VALUE
// strings sorted by key, or nil if neither is set.
func (c *NixConfig) GetBuildEnv() []string {
	return mergeEnvToSlice(c.Env, c.BuildEnv)
}

// GetCopyEnv returns env vars for `nix copy`: the global env merged with
// copy-specific env (specific keys override global). Returns KEY=VALUE
// strings sorted by key, or nil if neither is set.
func (c *NixConfig) GetCopyEnv() []string {
	return mergeEnvToSlice(c.Env, c.CopyEnv)
}

// GetNixosInstallEnv returns env vars for `nixos-install`: the global env
// merged with nixos-install-specific env (specific keys override global).
// Returns KEY=VALUE strings sorted by key, or nil if neither is set.
func (c *NixConfig) GetNixosInstallEnv() []string {
	return mergeEnvToSlice(c.Env, c.NixosInstallEnv)
}

// GetProfileAddEnv returns env vars for the package version check and profile
// install. Step-specific keys override global ones. Returns sorted KEY=VALUE
// strings, or nil if neither environment is set.
func (c *NixConfig) GetProfileAddEnv() []string {
	return mergeEnvToSlice(c.Env, c.ProfileAddEnv)
}

// mergeEnvToSlice merges a global env map with a specific env map (specific
// overrides global on key conflicts), then returns sorted "KEY=VALUE" strings.
// Returns nil if both maps are empty.
func mergeEnvToSlice(global, specific map[string]string) []string {
	if len(global) == 0 && len(specific) == 0 {
		return nil
	}

	merged := make(map[string]string, len(global)+len(specific))
	maps.Copy(merged, global)

	// Specific overrides global.
	maps.Copy(merged, specific)

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	result := make([]string, 0, len(merged))
	for _, k := range keys {
		result = append(result, k+"="+merged[k])
	}

	return result
}
