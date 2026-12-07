package phaseops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalNixBuildInheritsSSHOptions(t *testing.T) {
	const options = `-o ProxyCommand="ssh -W %h:%p jump.test"`

	t.Setenv("NIX_SSHOPTS", options)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	recorded := stubCommandArgv(t, "nix", `printf '%s' "$NIX_SSHOPTS" > "$0.env"`+
		"\nprintf '%s\\n' /nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub\n")
	target := newRemoteMachine("192.0.2.10")
	target.SSH.ExtraFlags = []string{"-o", "ConnectTimeout=12"}
	require.NoError(t, target.InitSSH("local-test", nixver.Info{}, options))

	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: newLocalInstallable(t), Machine: target}
	exc, phaseLog := realExecutionerFor(t, target)
	_, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)

	assert.Equal(t, options, readPhaseTestFile(t, strings.TrimSuffix(recorded, ".argv")+".env"))
	assert.NotContains(t, testutil.LastCommandLine(t, phaseLog), "NIX_SSHOPTS")
}

func TestLocalNixBuildKeepsExplicitEmptySSHOptions(t *testing.T) {
	t.Setenv("NIX_SSHOPTS", "-o ConnectTimeout=3")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	recorded := stubCommandArgv(t, "nix", `printf '%s' "${NIX_SSHOPTS-unset}" > "$0.env"`+
		"\nprintf '%s\\n' /nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub\n")
	inst := newLocalInstallable(t)
	inst.Nix.Env = map[string]string{"NIX_SSHOPTS": "-o ConnectTimeout=5"}
	inst.Nix.BuildEnv = map[string]string{"NIX_SSHOPTS": ""}
	mach := newLocalTransferMachine(t, true)
	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: mach}
	exc, _ := realExecutionerFor(t, mach)

	_, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)
	assert.Empty(t, readPhaseTestFile(t, strings.TrimSuffix(recorded, ".argv")+".env"))
}

func TestCopyClosureUsesTheSelectedSSHConfig(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "alt config")
	require.NoError(t, os.WriteFile(config, []byte("Host *\n Port 2222\n"), 0o600))

	nixOptions := "-F '" + config + "' -o ConnectTimeout=12"
	t.Setenv("NIX_SSHOPTS", nixOptions)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	target := newRemoteMachine("192.0.2.10")
	require.NoError(t, target.InitSSH("local-test", nixver.Info{}, nixOptions))

	recorded := stubCommandArgv(t, "nix", `printf '%s' "$NIX_SSHOPTS" > "$0.env"`+"\n")
	inst := newLocalInstallable(t)
	// Copy options replace the inherited flags, but cannot drop the shared -F.
	inst.Nix.CopyEnv = map[string]string{"NIX_SSHOPTS": "-o ConnectTimeout=3"}
	leaf := &fleet.FleetLeaf{Installable: inst, Machine: target}
	built := installable.MetaBuild{Closure: "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub"}
	exc, phaseLog := realExecutionerFor(t, target)

	require.NoError(t, CopyClosure(exc, leaf, built, false))

	want := "-o ConnectTimeout=3 -F '" + config + "' -o StrictHostKeyChecking=accept-new"
	assert.Equal(t, want, readPhaseTestFile(t, strings.TrimSuffix(recorded, ".argv")+".env"))
	assert.NotContains(t, testutil.LastCommandLine(t, phaseLog), "NIX_SSHOPTS")
}

func TestCopyClosureRejectsInconsistentSSHConfig(t *testing.T) {
	t.Setenv("NIX_SSHOPTS", "")

	leaf := namedBuilderTestLeaf(t)
	dest := leaf.Machine.GetActiveSSH().NixStoreURL()
	built := installable.MetaBuild{
		Closure:       "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub",
		StoreURL:      dest, // Equal aliases must not hide a different config file.
		SSHConfigFile: "/builder/ssh_config",
	}
	assert.False(t, CanSkipClosureCopy(leaf, built, false))

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)
	require.ErrorContains(t, CopyClosure(exc, leaf, built, false), "same SSH config file")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))

	built = installable.MetaBuild{Closure: built.Closure}
	leaf.Installable.BuildOn = ""
	leaf.Installable.Nix.CopyEnv = map[string]string{"NIX_SSHOPTS": "-F /other/config"}
	require.ErrorContains(t, CopyClosure(exc, leaf, built, false), "different SSH config file")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}
