package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
)

// Exercise the same fixture as nix:check-config through the real Go decoder.
// Include values with different Nix and Go representations, and explicit
// zero or empty values whose absence would change runtime behavior.
func TestProjectSchemaDecodesIntoGo(t *testing.T) {
	t.Parallel()
	requireNix(t)

	fixture := filepath.Join("..", "..", "nix", "config", "testdata", "panix.nix")
	project, err := evaluateProject(fixture, nil)
	require.NoError(t, err)

	resolved, err := flags.Resolve(project.Flags, flags.Args{})
	require.NoError(t, err)

	assert.Equal(t, 2*time.Hour, resolved.Timeout.Duration())
	assert.Equal(t, "switch", resolved.ActivationMode.Get("packages"))
	assert.True(t, resolved.Snapshot.OnRetry)

	flake, ok := project.Fleet.Flakes.Get("alpha")
	require.True(t, ok)
	packages, ok := flake.Installables.Get("packages")
	require.True(t, ok)
	output, ok := packages.Get("alpha")
	require.True(t, ok)
	assert.Equal(t, "zulu", output.BuildOn)
	assert.Equal(t, []string{}, output.Nix.BuildDefaultFlags)
	assert.Equal(t, []string{"--to", "$PANIX_STORE_URL", "--no-check-sigs"}, output.Nix.CopyDefaultFlags)
	assert.Nil(t, output.Nix.ProfileAddCommand, "Go supplies the stock package command when unset")

	host, ok := output.Machines.Get("zulu")
	require.True(t, ok)
	assert.Equal(t, []string{}, host.RsyncDefaultFlags)
	assert.Equal(t, []string{"rsync"}, host.RsyncCommand)
	assert.Equal(t, []string{"nixos-generate-config"}, host.HardwareConfig.Generate.Command)
	assert.Equal(t, []string{"install", "--no-confirm"}, host.Bootstrap.Nix.Args)
	assert.Equal(t, []string{"tar"}, host.Bootstrap.Kexec.TarCommand)
	require.Len(t, host.Secrets, 2)
	assert.Equal(t, new(uint(0)), host.Secrets[0].UID)
	assert.Equal(t, new(uint(0)), host.Secrets[0].GID)
	assert.Equal(t, attributes.FileMode(0o600), host.Secrets[0].Permissions)

	preset, ok := project.OutputTypes.Get("zCustom")
	require.True(t, ok)
	assert.Equal(t, new(false), preset.SetProfile)

	t.Run("override selects before Go initializes the fleet", func(t *testing.T) {
		t.Parallel()

		conf, loadErr := loadProjectConfig(flags.Args{Config: fixture, TagOverride: []string{"target"}})
		require.NoError(t, loadErr)

		assert.Equal(t, []string{"target"}, conf.Flags.Tags)
		require.Equal(t, 1, conf.Fleet.MachineCount())
		require.NoError(t, conf.initSelectedFleet())

		for leaf := range conf.Fleet.AllMachines() {
			assert.Equal(t, "target", leaf.Machine.Name.String())
			assert.Empty(t, leaf.Machine.Tags, "implicit selectors must not be added to machine metadata")
			assert.NotNil(t, leaf.Machine.Logs)
		}
	})
}
