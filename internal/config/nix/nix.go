package nix

import (
	"maps"
	"sort"

	"github.com/mihakrumpestar/panix/pkg/structdefault"
)

//nolint:lll
type NixConfig struct {
	// Default flags replace the built-in base flags for each command when set.
	// The lists carrying a value panix computes at run time (copy, nixos-install,
	// profile add, both nix-env lists) may reference it as $PANIX_* (see
	// runtimevars); the other lists are passed through verbatim.
	ExperimentalFeatures              []string `json:"experimental_features,omitempty" desc:"List of flags to enable nix experimental features, set to [] to pass none" default:"[--extra-experimental-features, nix-command flakes]"`
	BuildDefaultFlags                 []string `json:"build_default_flags,omitempty" desc:"List of base flags for 'nix build', set to [] to pass none" default:"[--no-link, --print-out-paths, --keep-going]"`
	CopyDefaultFlags                  []string `json:"copy_default_flags,omitempty" desc:"Flags for 'nix copy', set to [] to pass none; $PANIX_STORE_URL is the destination store" default:"[--to, $PANIX_STORE_URL, --no-check-sigs]"`
	NixosInstallDefaultFlags          []string `json:"nixos_install_default_flags,omitempty" desc:"Flags for 'nixos-install', set to [] to pass none; $PANIX_CLOSURE is the built system and /mnt the target root" default:"[--no-root-passwd, --no-channel-copy, --system, $PANIX_CLOSURE, --root, /mnt]"`
	ProfileAddDefaultFlags            []string `json:"profile_add_default_flags,omitempty" desc:"Flags and operands for 'nix profile add', $PANIX_CLOSURE is the package closure" default:"[$PANIX_CLOSURE]"`
	NixEnvListGenerationsDefaultFlags []string `json:"nix_env_list_generations_default_flags,omitempty" desc:"Flags and operands for listing generations, $PANIX_PROFILE_PATH is the profile path" default:"[--profile, $PANIX_PROFILE_PATH, --list-generations]"`
	NixEnvSetDefaultFlags             []string `json:"nix_env_set_default_flags,omitempty" desc:"Flags and operands for setting the profile, $PANIX_PROFILE_PATH is the profile path and $PANIX_CLOSURE the closure" default:"[--profile, $PANIX_PROFILE_PATH, --set, $PANIX_CLOSURE]"`

	// Command prefixes replace the executable and nix subcommand a step runs, so
	// it can be delegated (e.g. 'nom build'); panix appends its flags after them.
	// Leave unset for the built-in prefix.
	BuildCommand        []string `json:"build_command,omitempty" desc:"Command prefix for builds, e.g. [nom, build] to monitor build output" validate:"nonempty,dive,required" default:"[nix, build]"`
	CopyCommand         []string `json:"copy_command,omitempty" desc:"Command prefix for closure copies, e.g. [nom, copy] to monitor transfers" validate:"nonempty,dive,required" default:"[nix, copy]"`
	NixosInstallCommand []string `json:"nixos_install_command,omitempty" desc:"Command prefix for the NixOS install" validate:"nonempty,dive,required" default:"[nixos-install]"`
	NixEnvCommand       []string `json:"nix_env_command,omitempty" desc:"Command prefix for profile reads and generation switches" validate:"nonempty,dive,required" default:"[nix-env]"`
	ProfileAddCommand   []string `json:"profile_add_command,omitempty" desc:"Command prefix for package profile installs, leave unset for [nix, profile, add], or [nix, profile, install] on Lix" validate:"nonempty,dive,required"`

	// Extra flags are appended after the default flags for each command.
	ExtraFlags        []string `json:"extra_flags,omitempty" desc:"List of extra flags applied to both 'nix build' and 'nix copy'"`
	BuildFlags        []string `json:"build_flags,omitempty" desc:"List of extra flags for 'nix build' command (e.g. [--max-jobs, 4])"`
	CopyFlags         []string `json:"copy_flags,omitempty" desc:"List of extra flags for 'nix copy' command (e.g. [--compress])"`
	NixosInstallFlags []string `json:"nixos_install_flags,omitempty" desc:"List of extra flags for 'nixos-install' command (e.g. [--no-bootloader])"`

	// Env sets environment variables for all nix commands. Some nix settings
	// are only available via env vars (e.g. NIX_USER_CONF_FILES, NIX_CONF_DIR,
	// NIX_DAEMON_SOCKET_PATH, NIX_STORE_DIR). Command-specific env fields
	// (build_env, copy_env, nixos_install_env, profile_add_env) are merged
	// on top of these, with specific keys overriding global ones.
	Env map[string]string `json:"env,omitempty" desc:"Environment variables applied to all nix commands (e.g. NIX_USER_CONF_FILES, NIX_STORE_DIR). Command-specific env fields override these."`

	// Command-specific env vars are merged on top of the global env field.
	// Keys in the specific map override the same keys in the global env.
	BuildEnv        map[string]string `json:"build_env,omitempty" desc:"Environment variables for 'nix build' only (merged on top of env)"`
	CopyEnv         map[string]string `json:"copy_env,omitempty" desc:"Environment variables for 'nix copy' only (merged on top of env)"`
	NixosInstallEnv map[string]string `json:"nixos_install_env,omitempty" desc:"Environment variables for 'nixos-install' only (merged on top of env)"`
	ProfileAddEnv   map[string]string `json:"profile_add_env,omitempty" desc:"Environment variables for 'nix profile add' only (merged on top of env)"`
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

// GetProfileAddEnv returns env vars for `nix profile add`: the global
// env merged with profile-install-specific env (specific keys override
// global). Returns KEY=VALUE strings sorted by key, or nil if neither is set.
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

// Init fills unset command and flag lists with their Go defaults. An explicit
// empty flag list is kept.
func (c *NixConfig) Init() {
	structdefault.Apply(c)
}
