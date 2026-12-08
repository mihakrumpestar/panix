package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigEvalPreservesExplicitEmptyMachineFlags(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "panix.nix"), `{
  fleet.local.nixosConfigurations.web = {
    ssh.hostname = "192.0.2.1";
    rsync_default_flags = [ ];
    hardware_config.generate = {
      command = [ "custom-hardware-generator" ];
      args = [ ];
    };
    bootstrap.kexec.curl_default_flags = [ ];
    bootstrap.nix = {
      args = [ ];
      curl_default_flags = [ ];
    };
  };
}`)
	stdout, _ := runSuccessfulCLI(t, root, isolatedFlakeEnv(t), "config", "eval")

	var result struct {
		Fleet fleet.Fleet `json:"fleet"`
	}

	require.NoError(t, json.Unmarshal(stdout, &result))
	require.Equal(t, 1, result.Fleet.MachineCount())

	for leaf := range result.Fleet.AllMachines() {
		machine := leaf.Machine
		assert.Equal(t, []string{}, machine.RsyncDefaultFlags, "rsync_default_flags")
		assert.Equal(t, []string{}, machine.HardwareConfig.Generate.Args, "hardware_config.generate.args")
		assert.Equal(t, []string{}, machine.Bootstrap.Kexec.CurlDefaultFlags, "bootstrap.kexec.curl_default_flags")
		assert.Equal(t, []string{}, machine.Bootstrap.Nix.Args, "bootstrap.nix.args")
		assert.Equal(t, []string{}, machine.Bootstrap.Nix.CurlDefaultFlags, "bootstrap.nix.curl_default_flags")
	}
}
