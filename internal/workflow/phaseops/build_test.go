package phaseops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // The subtests share the fixture and its process-wide cache environment.
func TestBuildAndCopyUseNamedBuilder(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// Maps decoded from Nix arrive in alphabetical order. The first machine
	// and the goroutine executing the build must not decide who builds.
	target := newRemoteMachine("10.0.0.1")
	target.SSH.ExtraFlags = []string{"-o", "ConnectTimeout=12"}
	builder := newRemoteMachine("10.0.0.2")
	builder.SSH.Port = 2222
	builder.SSH.ExtraFlags = []string{"-o", "ConnectTimeout=34"}

	require.NoError(t, target.InitSSH("local-test", nixver.Info{}))
	require.NoError(t, builder.InitSSH("local-test", nixver.Info{}))

	inst := newLocalInstallable(t)
	inst.Machines.Set("app", target)
	inst.Machines.Set("z-builder", builder)
	inst.BuildOn = "z-builder"

	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: target}

	buildExec, buildLog := testutil.NewDryRunExecutioner(t, target, phase.Build)
	built, err := BuildInstallable(buildExec, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)

	buildLine := testutil.LastCommandLine(t, buildLog)
	assert.Contains(t, buildLine, "--store ssh-ng://root@10.0.0.2:2222")
	assert.Contains(t, buildLine, "ConnectTimeout=34")
	assert.NotContains(t, buildLine, "ConnectTimeout=12")
	assert.Equal(t, "ssh-ng://root@10.0.0.2:2222", built.StoreURL)

	snapshot, err := json.Marshal(built)
	require.NoError(t, err)
	assert.JSONEq(t, `{"closure":"system_BUILD_OUTPUT_PATH_PLACEHOLDER"}`, string(snapshot))

	inst.Preset.Bootstrap = installable.BootstrapNixOS

	for _, tt := range []struct {
		name            string
		transferClosure bool
		destination     string
	}{
		{"installer tool goes to the live store", false, "ssh-ng://root@10.0.0.1:22 "},
		{"system closure goes to the future root", true, "ssh-ng://root@10.0.0.1:22?remote-store=local?root=/mnt "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			copyExec, copyLog := testutil.NewDryRunExecutioner(t, target, phase.Transfer)
			require.NoError(t, CopyClosure(copyExec, leaf, built, tt.transferClosure))

			copyLine := testutil.LastCommandLine(t, copyLog)
			assert.Contains(t, copyLine, "--from ssh-ng://root@10.0.0.2:2222")
			assert.Contains(t, copyLine, "--to "+tt.destination)
			assert.Contains(t, copyLine, "ConnectTimeout=12", "the copy must retain the destination's SSH options")
			assert.NotContains(t, copyLine, "ConnectTimeout=34")
		})
	}
}

func TestBuildInstallable_RejectsConflictingStore(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	builder := newRemoteMachine("10.0.0.2")
	require.NoError(t, builder.InitSSH("local-test", nixver.Info{}))

	inst := newLocalInstallable(t)
	inst.BuildOn = "builder"
	inst.Machines.Set("builder", builder)
	inst.Nix.BuildFlags = []string{"--store", "local"}

	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: builder}
	exc, phaseLog := testutil.NewDryRunExecutioner(t, builder, phase.Build)
	_, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "system", "")

	assert.Empty(t, testutil.CommandLines(t, phaseLog))
	require.ErrorContains(t, err, "--store")
}

func newRemoteMachine(hostname string) *machine.Machine {
	machineI := &machine.Machine{}
	machineI.Init(hostname, nil)
	machineI.SSH.Hostname = hostname
	machineI.SSH.Port = 22
	machineI.SSH.Username = "root"

	return machineI
}

// newLocalInstallable returns an installable without a named builder, with nix
// defaults, matching config init.
func newLocalInstallable(t *testing.T) *installable.Installable {
	t.Helper()

	inst := &installable.Installable{}
	inst.Nix.Init()

	inst.Machines = atomicorderedmap.New[string, *machine.Machine]()

	return inst
}

// TestNixBuildCommand_OutLinkReplacesNoLink swaps --no-link for
// --out-link while keeping the other default flags.
func TestNixBuildCommand_OutLinkReplacesNoLink(t *testing.T) {
	t.Parallel()

	inst := newLocalInstallable(t)

	cmd := nixBuildCommand(inst, []string{"flake#attr"}, ".panix/my-flake/nixosConfigurations/server1", "")

	assert.Equal(t, -1, slices.Index(cmd, "--no-link"), "--no-link must be dropped: %v", cmd)

	outLinkIdx := slices.Index(cmd, "--out-link")
	require.NotEqual(t, -1, outLinkIdx, "command must contain --out-link: %v", cmd)
	assert.Equal(t, ".panix/my-flake/nixosConfigurations/server1", cmd[outLinkIdx+1])

	assert.Contains(t, cmd, "--print-out-paths")
	assert.Contains(t, cmd, "--keep-going")
}

// TestNixBuildCommand_NoOutLinkKeepsNoLink keeps the default flags
// unchanged when no outlink is requested.
func TestNixBuildCommand_NoOutLinkKeepsNoLink(t *testing.T) {
	t.Parallel()

	inst := newLocalInstallable(t)

	cmd := nixBuildCommand(inst, []string{"flake#attr"}, "", "")

	assert.Contains(t, cmd, "--no-link")
	assert.Equal(t, -1, slices.Index(cmd, "--out-link"))
}

// TestCombineBuildFlags_CustomDefaultsWithoutNoLink handles custom default
// flags that contain no --no-link.
func TestCombineBuildFlags_CustomDefaultsWithoutNoLink(t *testing.T) {
	t.Parallel()

	inst := newLocalInstallable(t)
	inst.Nix.BuildDefaultFlags = []string{"--print-out-paths"}

	cmd := nixBuildCommand(inst, []string{"flake#attr"}, "out/link", "")

	assert.Equal(t, []string{
		"nix", "build", "--extra-experimental-features", "nix-command flakes",
		"--print-out-paths", "--out-link", "out/link", "flake#attr",
	}, cmd)
}

// TestCombineBuildFlags_DoesNotMutateConfiguredFlags guards the caller's
// configured slice: combineBuildFlags must clone before rewriting, since the
// same config is used for repeated builds.
func TestCombineBuildFlags_DoesNotMutateConfiguredFlags(t *testing.T) {
	t.Parallel()

	cfg := &nix.NixConfig{BuildDefaultFlags: []string{"--no-link", "--print-out-paths", "--keep-going"}}
	before := slices.Clone(cfg.BuildDefaultFlags)

	got := combineBuildFlags(cfg, ".panix/link")

	assert.Equal(t, before, cfg.BuildDefaultFlags, "the configured slice must stay untouched")
	assert.Equal(t, []string{"--print-out-paths", "--keep-going", "--out-link", ".panix/link"}, got)
}

// TestNixBuildCommand_CommandOverride verifies issue #35: the build command can
// be delegated to a drop-in monitor without losing the flags panix depends on.
func TestNixBuildCommand_CommandOverride(t *testing.T) {
	t.Parallel()

	inst := newLocalInstallable(t)
	inst.Nix.BuildCommand = []string{"nom", "build"}

	cmd := nixBuildCommand(inst, []string{"flake#attr"}, "", "")

	assert.Equal(t, []string{
		"nom", "build",
		"--extra-experimental-features", "nix-command flakes",
		"--no-link", "--print-out-paths", "--keep-going",
		"flake#attr",
	}, cmd)
}

type copyRouteTestCase struct {
	name         string
	defaultFlags []string
	extraFlags   []string
	copyFlags    []string
	command      []string
	wantError    string
}

//nolint:paralleltest // Cache setup is process-wide via t.Setenv.
func TestCopyClosure_BuiltInRoutes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	const (
		destination = "ssh-ng://root@10.0.0.1:22"
		source      = "ssh-ng://root@10.0.0.2:22"
		wrongStore  = "ssh-ng://root@10.0.0.3:22"
	)

	tests := []copyRouteTestCase{
		{name: "built-in defaults"},
		{name: "missing destination", defaultFlags: []string{}, wantError: "--to"},
		{name: "wrong destination", defaultFlags: []string{"--to", wrongStore}, wantError: "--to"},
		{name: "extra flags override destination", extraFlags: []string{"--to", wrongStore}, wantError: "--to"},
		{name: "copy flags override destination", copyFlags: []string{"--to", wrongStore}, wantError: "--to"},
		{name: "attached destination flag", copyFlags: []string{"--to=" + wrongStore}, wantError: "--to"},
		{name: "end of options before destination", defaultFlags: []string{"--", "--to", destination}, wantError: "--to"},
		{name: "copy flags override source", copyFlags: []string{"--from", wrongStore}, wantError: "--from"},
		{name: "destination from extra flags", defaultFlags: []string{}, extraFlags: []string{"--to", destination}},
		{name: "reordered default flags", defaultFlags: []string{"--no-check-sigs", "--to", "$PANIX_STORE_URL", "--keep-going"}},
		{name: "unavailable runtime variable", defaultFlags: []string{"--to", "$PANIX_CLOSURE"}, wantError: "PANIX_CLOSURE"},
		{name: "custom routing", command: []string{"nom", "copy"}, defaultFlags: []string{"--destination", "$PANIX_STORE_URL"}},
	}

	target := newRemoteMachine("10.0.0.1")
	require.NoError(t, target.InitSSH("local-test", nixver.Info{}))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runCopyRouteTestCase(t, tt, target, source, destination)
		})
	}
}

func runCopyRouteTestCase(t *testing.T, tt copyRouteTestCase, target *machine.Machine, source, destination string) {
	t.Helper()

	inst := newLocalInstallable(t)
	inst.BuildOn = "builder" // Copy may not look up the builder.

	if tt.defaultFlags != nil {
		inst.Nix.CopyDefaultFlags = tt.defaultFlags
	}

	if tt.command != nil {
		inst.Nix.CopyCommand = tt.command
	}

	inst.Nix.ExtraFlags = tt.extraFlags
	inst.Nix.CopyFlags = tt.copyFlags

	built := installable.MetaBuild{Closure: "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub", StoreURL: source}
	leaf := &fleet.FleetLeaf{Installable: inst, Machine: target}
	exc, phaseLog := testutil.NewDryRunExecutioner(t, target, phase.Transfer)
	err := CopyClosure(exc, leaf, built, false)

	if tt.wantError != "" {
		assert.Empty(t, testutil.CommandLines(t, phaseLog), "routing failures must precede copy execution")
		require.ErrorContains(t, err, tt.wantError)

		return
	}

	require.NoError(t, err)

	line := testutil.LastCommandLine(t, phaseLog)
	if tt.command != nil {
		assert.Contains(t, line, "nom copy --extra-experimental-features nix-command flakes --from "+source+" --destination "+destination)
	} else {
		assert.Contains(t, line, "nix copy --from "+source+" --to "+destination+" ")
	}
}

// A configured build command must be able to satisfy the store-path contract end
// to end: the executed binary runs through the real PTY transport and its last
// output line is the closure. The argv-only tests elsewhere cannot prove that.
func TestBuildInstallable_CommandOverrideEndToEnd(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "build-stub")

	const storePath = "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub"

	// Mimics a drop-in: prints progress noise, then the path last.
	script := "#!/bin/sh\necho 'building something'\necho '" + storePath + "'\n"
	//nolint:gosec // the stub must be executable for the PTY transport to run it
	require.NoError(t, os.WriteFile(binPath, []byte(script), 0o755))

	inst := newLocalInstallable(t)
	inst.Nix.BuildCommand = []string{binPath, "build"}

	mach := newLocalTransferMachine(t, true)
	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: mach}

	exc, phaseLog := realExecutionerFor(t, mach)

	got, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "stub build", "")
	require.NoError(t, err)
	assert.Equal(t, storePath, got.Closure, "the last output line is the closure")
	assert.Empty(t, got.StoreURL, "no named store for a local build")
	assert.NotContains(t, testutil.LastCommandLine(t, phaseLog), "--store", "build_on omitted: build in the local store")
}

// The same stub without a store path as its last line must fail loudly, which is
// the contract documented for build_command.
func TestBuildInstallable_CommandOverrideWithoutStorePathFails(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "bad-stub")

	script := "#!/bin/sh\necho 'built fine'\necho 'done'\n"
	//nolint:gosec // the stub must be executable for the PTY transport to run it
	require.NoError(t, os.WriteFile(binPath, []byte(script), 0o755))

	inst := newLocalInstallable(t)
	inst.Nix.BuildCommand = []string{binPath, "build"}

	mach := newLocalTransferMachine(t, true)
	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: mach}

	exc, _ := realExecutionerFor(t, mach)

	_, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "stub build", "")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNoBuildOutputs)
}

// The last line must be a full store path, not merely a string that starts like
// one: a banner, a TUI footer or a truncated capture would otherwise pass.
func TestIsStorePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"real path", "/nix/store/p0qzdv6bk2gxncwj99vqfaxvhg6fa7b4-h", true},
		{"path with name suffix", "/nix/store/8cmwhblx6ic1w6kg5khcw3gz8bcjnjsn-slowbuild", true},
		{"bare prefix", "/nix/store/", false},
		{"truncated hash", "/nix/store/p0qzdv6bk-ghc", false},
		{"bad hash chars", "/nix/store/eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee-x", false},
		{"tui footer", "Finished at 22:34:58 after 0s", false},
		{"ansi wrapped path", "\x1b[1m/nix/store/p0qzdv6bk2gxncwj99vqfaxvhg6fa7b4-h\x1b[0m", false},
		{"empty", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, isStorePath(tt.in))
		})
	}
}
