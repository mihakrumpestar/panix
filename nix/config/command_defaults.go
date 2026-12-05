package nixconfig

import (
	"encoding/json"
	"slices"
)

// The catalog is keyed by command family, then by the schema's argv field.
// Go reads the fixed arguments and stock prefixes; Nix fills deployment defaults.
type commandCatalog map[string]map[string][]string

var stockCommands = decodeStockCommands()

func decodeStockCommands() commandCatalog {
	var defaults commandCatalog

	err := json.Unmarshal([]byte(commandDefaults), &defaults)
	if err != nil {
		panic("decode embedded command defaults: " + err.Error())
	}

	return defaults
}

// NixExperimentalFeatures returns the fixed feature arguments used by internal Nix commands.
func NixExperimentalFeatures() []string {
	return slices.Clone(stockCommands["nix"]["experimental_features"])
}

// StockNixosInstallCommand returns the stock prefix for nixos-install.
func StockNixosInstallCommand() []string {
	return slices.Clone(stockCommands["nix"]["nixos_install_command"])
}

// IsStockNixBuildCommand reports whether the prefix is exactly the built-in build command.
func IsStockNixBuildCommand(command []string) bool {
	return slices.Equal(command, stockCommands["nix"]["build_command"])
}

// IsStockNixCopyCommand reports whether the prefix is exactly the built-in copy command.
func IsStockNixCopyCommand(command []string) bool {
	return slices.Equal(command, stockCommands["nix"]["copy_command"])
}

// IsStockRsyncCommand reports whether the prefix is exactly the built-in rsync command.
func IsStockRsyncCommand(command []string) bool {
	return slices.Equal(command, stockCommands["rsync"]["rsync_command"])
}

// IsStockGenerationList reports whether both the command and its flags are unchanged.
func IsStockGenerationList(command, flags []string) bool {
	return slices.Equal(command, stockCommands["nix"]["nix_env_command"]) &&
		slices.Equal(flags, stockCommands["nix"]["nix_env_list_generations_default_flags"])
}
