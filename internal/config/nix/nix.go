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
	ExperimentalFeatures              []string `json:"experimental_features,omitzero"`
	BuildDefaultFlags                 []string `json:"build_default_flags,omitzero"`
	CopyDefaultFlags                  []string `json:"copy_default_flags,omitzero"`
	NixosInstallDefaultFlags          []string `json:"nixos_install_default_flags,omitzero"`
	ProfileAddDefaultFlags            []string `json:"profile_add_default_flags,omitzero"`
	NixEnvListGenerationsDefaultFlags []string `json:"nix_env_list_generations_default_flags,omitzero"`
	NixEnvSetDefaultFlags             []string `json:"nix_env_set_default_flags,omitzero"`

	// Command prefixes replace the executable and nix subcommand a step runs, so
	// it can be delegated (e.g. 'nom build'); panix appends its flags after them.
	// Leave unset for the built-in prefix.
	BuildCommand        []string `json:"build_command,omitempty"`
	CopyCommand         []string `json:"copy_command,omitempty"`
	NixosInstallCommand []string `json:"nixos_install_command,omitempty"`
	NixEnvCommand       []string `json:"nix_env_command,omitempty"`
	ProfileAddCommand   []string `json:"profile_add_command,omitempty"`

	// Extra flags are appended after the default flags for each command.
	ExtraFlags        []string `json:"extra_flags,omitempty"`
	BuildFlags        []string `json:"build_flags,omitempty"`
	CopyFlags         []string `json:"copy_flags,omitempty"`
	NixosInstallFlags []string `json:"nixos_install_flags,omitempty"`

	// Env sets environment variables for all nix commands. Some nix settings
	// are only available via env vars (e.g. NIX_USER_CONF_FILES, NIX_CONF_DIR,
	// NIX_DAEMON_SOCKET_PATH, NIX_STORE_DIR). Command-specific env fields
	// (build_env, copy_env, nixos_install_env, profile_add_env) are merged
	// on top of these, with specific keys overriding global ones.
	Env map[string]string `json:"env,omitempty"`

	// Command-specific env vars are merged on top of the global env field.
	// Keys in the specific map override the same keys in the global env.
	BuildEnv        map[string]string `json:"build_env,omitempty"`
	CopyEnv         map[string]string `json:"copy_env,omitempty"`
	NixosInstallEnv map[string]string `json:"nixos_install_env,omitempty"`
	ProfileAddEnv   map[string]string `json:"profile_add_env,omitempty"`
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
