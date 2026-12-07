package transfer

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/internal/workflow/build"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransferChecksLiveAndFutureStoresEvenOnBuilder(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	info := testutil.StubNixDetection(t)
	leaf := newRemoteBuildLeaf(t, info)
	handler := Handler{}

	assert.False(t, handler.ShouldSkip(leaf), "a lone builder is not evidence that a closure was built")

	runBuild(t, leaf)

	// A single builder has the closure in the live store, not in the future
	// root on the same SSH endpoint while NixOS bootstrap is in progress.
	leaf.Installable.Preset.Bootstrap = installable.BootstrapNixOS
	assert.False(t, handler.ShouldSkip(leaf), "the /mnt store is not the live build store")

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)
	require.NoError(t, handler.RunPhase(exc, leaf))
	assert.Contains(t, testutil.LastCommandLine(t, phaseLog),
		"--from ssh-ng://root@10.0.0.2:22 --to ssh-ng://root@10.0.0.2:22?remote-store=local?root=/mnt ")

	leaf.Machine.MetaInspect.Store(&machine.MetaInspect{Bootstrapped: true})

	other := newTransferMachine(t, "other", "10.0.0.1", "", info)
	leaf.Installable.Machines = append(leaf.Installable.Machines, tree.Entry[*machine.Machine]{Key: "other", Value: other})
	assert.False(t, handler.ShouldSkip(leaf), "Nix checks even equal remote store URLs")

	exc, phaseLog = testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)
	require.NoError(t, handler.RunPhase(exc, leaf))
	assert.Contains(t, testutil.LastCommandLine(t, phaseLog),
		"--from ssh-ng://root@10.0.0.2:22 --to ssh-ng://root@10.0.0.2:22 ")
}

func TestTransferPinsBuildStoreAcrossSSHChange(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	leaf := newRemoteBuildLeaf(t, testutil.StubNixDetection(t))
	runBuild(t, leaf)

	leaf.Machine.State.Store(&machine.State{ActiveSSH: machine.SSHTypeBootstrap})
	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)

	assert.False(t, Handler{}.ShouldSkip(leaf), "the builder's new active endpoint is not the build store")
	require.NoError(t, Handler{}.RunPhase(exc, leaf))
	assert.Contains(t, testutil.LastCommandLine(t, phaseLog),
		"--from ssh-ng://root@10.0.0.2:22 --to ssh-ng://root@10.0.0.3:22 ")
}

func TestTransferRejectsActiveLocalTargetForRemoteBuild(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	info := testutil.StubNixDetection(t)
	leaf := newRemoteBuildLeaf(t, info)
	runBuild(t, leaf)

	target := newTransferMachine(t, "app", "10.0.0.1", "local-test", info)
	target.State.Store(&machine.State{ActiveSSH: machine.SSHTypeBootstrap})
	leaf.Installable.Machines = append(leaf.Installable.Machines, tree.Entry[*machine.Machine]{Key: "app", Value: target})
	leaf.Machine = target

	exc, phaseLog := testutil.NewDryRunExecutioner(t, target, phase.Transfer)
	assert.False(t, Handler{}.ShouldSkip(leaf))
	require.ErrorContains(t, Handler{}.RunPhase(exc, leaf), "active local SSH")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}

func TestTransferPreservesLocalBuildRouting(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	info := testutil.StubNixDetection(t)
	leaf := newRemoteBuildLeaf(t, info)
	leaf.Installable.BuildOn = ""
	runBuild(t, leaf)

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)
	assert.False(t, Handler{}.ShouldSkip(leaf), "a local build's closure is not on a remote target")
	require.NoError(t, Handler{}.RunPhase(exc, leaf))
	copyLine := testutil.LastCommandLine(t, phaseLog)
	assert.Contains(t, copyLine, "--to ssh-ng://root@10.0.0.2:22 ")
	assert.NotContains(t, copyLine, "--from")

	leaf.Machine = newTransferMachine(t, "local", "local-test", "", info)
	assert.True(t, Handler{}.ShouldSkip(leaf), "a local build's closure is already in the local store")
}

func TestTransferRejectsMissingRemoteStore(t *testing.T) {
	t.Parallel()

	leaf := newRemoteBuildLeaf(t, nixver.Info{})
	leaf.Installable.MetaBuild = &installable.MetaBuild{Closure: "system-closure"}
	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)

	assert.False(t, Handler{}.ShouldSkip(leaf))
	require.ErrorContains(t, Handler{}.RunPhase(exc, leaf), "source store; rerun the build phase")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}

func newRemoteBuildLeaf(t *testing.T, info nixver.Info) *fleet.FleetLeaf {
	t.Helper()

	builder := newTransferMachine(t, "builder", "10.0.0.2", "10.0.0.3", info)
	out := &installable.Installable{
		BuildOn:  "builder",
		Nix:      *testutil.NewNixConfig(),
		Machines: tree.Entries[*machine.Machine]{{Key: "builder", Value: builder}},
	}

	return &fleet.FleetLeaf{Flake: &flake.Flake{URL: "path:/test"}, Installable: out, Machine: builder}
}

func newTransferMachine(t *testing.T, name, hostname, bootstrapHostname string, info nixver.Info) *machine.Machine {
	t.Helper()

	mach := testutil.NewMachine()
	mach.Init(name, nil)
	mach.SSH.Hostname = hostname
	mach.Bootstrap.SSH.Hostname = bootstrapHostname
	require.NoError(t, mach.InitSSH("local-test", info, "-F none"))

	return mach
}

func runBuild(t *testing.T, leaf *fleet.FleetLeaf) {
	t.Helper()

	exc, _ := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Build)
	require.NoError(t, build.Handler{}.RunPhase(exc, leaf))
}

// TestRunPhase_NilMetaBuildErrorsCleanly verifies the guard for transfer
// without build (e.g. --skip-phases=build): MetaBuild is produced by the
// Build phase, so a nil MetaBuild must produce an actionable error instead
// of the nil-pointer panic it caused before the guard.
func TestRunPhase_NilMetaBuildErrorsCleanly(t *testing.T) {
	t.Parallel()

	handler := Handler{}

	leaf := &fleet.FleetLeaf{
		Flake:       &flake.Flake{},
		Installable: &installable.Installable{}, // MetaBuild intentionally nil
		Machine:     &machine.Machine{},
	}

	// The guard fires before the executioner is used, so nil exc is safe.
	err := handler.RunPhase(nil, leaf)

	require.Error(t, err)
	assert.EqualError(t, err, "transfer requires the build phase to have produced a closure")
}
