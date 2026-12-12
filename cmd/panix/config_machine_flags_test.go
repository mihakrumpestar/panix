package main

import (
	"encoding/json/v2"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigEvalPreservesExplicitEmptyMachineFlags(t *testing.T) {
	t.Parallel()

	root := nixTestProject(t)
	writeFixtureFile(t, filepath.Join(root, "panix.nix"), `{
  fleet.local.nixosConfigurations.web = {
    ssh.hostname = "192.0.2.1";
    rsyncDefaultFlags = [ ];
    hardwareConfig.generate = {
      command = [ "custom-hardware-generator" ];
      args = [ ];
    };
    bootstrap.kexec.curlDefaultFlags = [ ];
    bootstrap.nix = {
      args = [ ];
      curlDefaultFlags = [ ];
    };
  };
}`)
	stdout, _ := runSuccessfulCLI(t, root, isolatedFlakeEnv(t), "config", "eval")

	var result struct {
		Fleet configEvalFleet `json:"fleet"`
	}

	require.NoError(t, json.Unmarshal(stdout, &result))
	machines := result.Fleet.Flakes["local"].Installables["nixosConfigurations"]["web"].Machines
	require.Len(t, machines, 1)
	require.Contains(t, machines, "web")
	host := machines["web"]
	assert.Equal(t, []string{}, host.RsyncDefaultFlags, "rsyncDefaultFlags")
	assert.Equal(t, []string{}, host.HardwareConfig.Generate.Args, "hardwareConfig.generate.args")
	assert.Equal(t, []string{}, host.Bootstrap.Kexec.CurlDefaultFlags, "bootstrap.kexec.curlDefaultFlags")
	assert.Equal(t, []string{}, host.Bootstrap.Nix.Args, "bootstrap.nix.args")
	assert.Equal(t, []string{}, host.Bootstrap.Nix.CurlDefaultFlags, "bootstrap.nix.curlDefaultFlags")
}
