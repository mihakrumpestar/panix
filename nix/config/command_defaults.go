package nixconfig

import (
	"encoding/json"
	"slices"
)

// Go only needs the fixed argv for internal commands and the exact stock
// prefixes for routing. The Nix projection supplies the deploy settings.
type stockCommandDefaults struct {
	Nix struct {
		ExperimentalFeatures              []string `json:"experimental_features"`
		BuildCommand                      []string `json:"build_command"`
		CopyCommand                       []string `json:"copy_command"`
		NixosInstallCommand               []string `json:"nixos_install_command"`
		NixEnvCommand                     []string `json:"nix_env_command"`
		NixEnvListGenerationsDefaultFlags []string `json:"nix_env_list_generations_default_flags"`
	} `json:"nix"`
	Rsync struct {
		Command []string `json:"rsync_command"`
	} `json:"rsync"`
}

var stockCommands = decodeStockCommands()

func decodeStockCommands() stockCommandDefaults {
	var defaults stockCommandDefaults

	err := json.Unmarshal([]byte(commandDefaults), &defaults)
	if err != nil {
		panic("decode embedded command defaults: " + err.Error())
	}

	return defaults
}

// NixExperimentalFeatures returns the fixed feature arguments used by internal Nix commands.
func NixExperimentalFeatures() []string {
	return slices.Clone(stockCommands.Nix.ExperimentalFeatures)
}

// StockNixosInstallCommand returns the stock prefix for nixos-install.
func StockNixosInstallCommand() []string {
	return slices.Clone(stockCommands.Nix.NixosInstallCommand)
}

// IsStockNixBuildCommand reports whether the prefix is exactly the built-in build command.
func IsStockNixBuildCommand(command []string) bool {
	return slices.Equal(command, stockCommands.Nix.BuildCommand)
}

// IsStockNixCopyCommand reports whether the prefix is exactly the built-in copy command.
func IsStockNixCopyCommand(command []string) bool {
	return slices.Equal(command, stockCommands.Nix.CopyCommand)
}

// IsStockRsyncCommand reports whether the prefix is exactly the built-in rsync command.
func IsStockRsyncCommand(command []string) bool {
	return slices.Equal(command, stockCommands.Rsync.Command)
}

// IsStockGenerationList reports whether both the command and its flags are unchanged.
func IsStockGenerationList(command, flags []string) bool {
	return slices.Equal(command, stockCommands.Nix.NixEnvCommand) &&
		slices.Equal(flags, stockCommands.Nix.NixEnvListGenerationsDefaultFlags)
}
