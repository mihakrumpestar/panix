package bootstrap

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Pins the bootstrap order: kexec, hardware config, disko. Disko's build
// evaluates the operator's configuration, which may import the generated
// hardware config.
func TestRunPhase_KexecThenHardwareConfigThenDisko(t *testing.T) {
	// Not parallel: t.Setenv forbids it. Sandbox XDG_CACHE_HOME so the
	// dry-run build stays out of the real user cache.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	leaf := newDiskoLeaf(t, true)
	leaf.Machine.HardwareConfig.Path = filepath.Join(t.TempDir(), "hardware-configuration.nix")
	leaf.Machine.Bootstrap.Kexec.Image = "https://example.com/kexec.tar.gz"
	leaf.Machine.Bootstrap.DiskEncryptionKeys = []attributes.TransferSource{
		{LocalPath: "/tmp/fake-disk.key", RemotePath: "/staging/disk.key"},
	}
	leaf.Machine.MetaInspect.Store(&machine.MetaInspect{IsRoot: true, RequiresKexec: true})

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Bootstrap)

	require.NoError(t, Handler{}.RunPhase(exc, leaf))

	lines := nonEmptyCommandLines(t, phaseLog)

	kexecIdx := indexOfCommandContaining(t, lines, "/kexec/run")
	verifyIdx := indexOfCommandContaining(t, lines, "cat /etc/os-release")
	rootProbeIdx := indexOfCommandContaining(t, lines, "id -u")
	configIdx := indexOfCommandContaining(t, lines, "nixos-generate-config --show-hardware-config --no-filesystems")
	buildIdx := indexOfCommandContaining(t, lines, "nix build")
	transferIdx := indexOfCommandContaining(t, lines, "/tmp/fake-disk.key /staging/disk.key")
	diskoIdx := indexOfCommandContaining(t, lines, "disko_BUILD_OUTPUT_PATH_PLACEHOLDER")

	assert.Less(t, kexecIdx, verifyIdx, "verify the installer only after kexec")
	assert.Less(t, verifyIdx, rootProbeIdx, "refresh rootness on the verified installer")
	assert.Less(t, rootProbeIdx, configIdx, "hardware config must be generated after kexec boots the installer")
	assert.Less(t, configIdx, buildIdx, "hardware config must exist before the disko build evaluates the configuration")
	assert.Less(t, transferIdx, diskoIdx, "the disk key goes to the live installer before disko runs")
	assert.Equal(t, machine.SSHTypeKexec, leaf.Machine.State.Load().ActiveSSH)
	assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/kexec")
	assert.NotContains(t, strings.Join(lines, "\n"), "rm -rf -- /tmp/panix-kexec-", "no cleanup after kexec takes over")
}

// nonEmptyCommandLines drops argv-less entries recorded by ExecFn wait loops.
func nonEmptyCommandLines(t *testing.T, phaseLog *phaselogs.PhaseLog) []string {
	t.Helper()

	return slices.DeleteFunc(testutil.CommandLines(t, phaseLog), func(line string) bool { return line == "" })
}

func indexOfCommandContaining(t *testing.T, lines []string, substr string) int {
	t.Helper()

	index := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, substr) })
	require.NotEqualf(t, -1, index, "no command containing %q in %v", substr, lines)

	return index
}

// hasCommandContaining reports whether any recorded line contains substr.
func hasCommandContaining(lines []string, substr string) bool {
	return slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, substr) })
}

// newMetaInspect returns the MetaInspect that atomicpointer.New creates and
// stores: the unprobed zero value (inspect skipped / nothing probed yet).
// The sibling unprobed state is nil, the JSON "null" round-trip state.
func newMetaInspect() *machine.MetaInspect {
	return atomicpointer.New[machine.MetaInspect]().Load()
}

var nixInstallSteps = []string{
	"curl --fail",
	"chmod +x /tmp/panix-installer-",
	"/installer install --no-confirm",
	"nix --version",
}

func dryNixInstall(t *testing.T) (*fleet.FleetLeaf, *executioner.Executioner, *phaselogs.PhaseLog) {
	t.Helper()

	leaf := newDiskoLeaf(t, true)
	leaf.Installable.Preset.Bootstrap = installable.BootstrapNixInstall
	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Bootstrap)

	return leaf, exc, phaseLog
}

// Pins the bootstrap order for the nix-install mode: fetch installer, mark
// it executable, run installer, verify. The verify probe must run after the
// installer, it refreshes MetaInspect.NixAvailable for the later phases.
func TestRunPhase_NixInstall_FetchInstallerThenRunInstallerThenVerify(t *testing.T) {
	t.Parallel()

	leaf, exc, phaseLog := dryNixInstall(t)
	leaf.Machine.MetaInspect.Store(&machine.MetaInspect{IsRoot: true})

	require.NoError(t, Handler{}.RunPhase(exc, leaf))

	lines := nonEmptyCommandLines(t, phaseLog)

	fetchIdx := indexOfCommandContaining(t, lines, "curl --fail")
	chmodIdx := indexOfCommandContaining(t, lines, "chmod +x /tmp/panix-installer-")
	runIdx := indexOfCommandContaining(t, lines, "/installer install --no-confirm")
	verifyIdx := indexOfCommandContaining(t, lines, "nix --version")

	assert.Less(t, fetchIdx, chmodIdx, "the installer must be fetched before it is marked executable")
	assert.Less(t, chmodIdx, runIdx, "the installer must be executable before it is run")
	assert.Less(t, runIdx, verifyIdx, "nix must be verified after the installer ran")

	assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/panix-nix-installer")

	assert.True(t, leaf.Machine.MetaInspect.Load().NixAvailable,
		"verification must refresh MetaInspect.NixAvailable")
}

// ShouldSkip matrix: the NixOS mode keys on Bootstrapped, the nix-install
// mode on NixAvailable, custom output types always skip; ForceBootstrap
// forces the phase in every mode. An unprobed MetaInspect (nil, or the zero
// value atomicpointer.New leaves) must never skip the bootstrap.
func TestShouldSkip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		mode  installable.BootstrapMode
		mi    *machine.MetaInspect
		force bool
		want  bool
	}{
		{"nixos: skip when bootstrapped", installable.BootstrapNixOS, &machine.MetaInspect{Bootstrapped: true}, false, true},
		{"nixos: run when not bootstrapped", installable.BootstrapNixOS, &machine.MetaInspect{Bootstrapped: false}, false, false},
		{"nixos: run when MetaInspect is nil", installable.BootstrapNixOS, nil, false, false},
		{"nixos: run when MetaInspect is the atomicpointer.New zero value", installable.BootstrapNixOS, newMetaInspect(), false, false},
		{"nixos: force runs when bootstrapped", installable.BootstrapNixOS, &machine.MetaInspect{Bootstrapped: true}, true, false},
		{"nix-install: skip when nix available", installable.BootstrapNixInstall, &machine.MetaInspect{NixAvailable: true}, false, true},
		{"nix-install: run when nix missing", installable.BootstrapNixInstall, &machine.MetaInspect{NixAvailable: false}, false, false},
		{"nix-install: run when MetaInspect is nil", installable.BootstrapNixInstall, nil, false, false},
		{"nix-install: run when MetaInspect is the atomicpointer.New zero value", installable.BootstrapNixInstall, newMetaInspect(), false, false},
		{"nix-install: force runs when nix available", installable.BootstrapNixInstall, &machine.MetaInspect{NixAvailable: true}, true, false},
		{"none: always skip", installable.BootstrapNone, &machine.MetaInspect{NixAvailable: false}, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			leaf := newDiskoLeaf(t, true)
			leaf.Installable.Preset.Bootstrap = tt.mode
			leaf.Machine.Bootstrap.ForceBootstrap = tt.force
			leaf.Machine.MetaInspect.Store(tt.mi)

			assert.Equal(t, tt.want, Handler{}.ShouldSkip(leaf))
		})
	}
}

// Install-condition matrix for the nix-install branch: the need for an
// install is settled by ShouldSkip (nix missing or forced), so once the phase
// runs the install step runs unless bootstrap.disable_nix_install opts out.
// The opt-out must hold even when the inspect gate was skipped, and the
// user-declared post_bootstrap_hooks always run. The skip when nix is already
// available is pinned by the ShouldSkip matrix.
func TestRunPhase_NixInstall_InstallCondition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		nixAvailable      bool
		disableNixInstall bool
		force             bool
		wantInstall       bool
	}{
		{"nix missing: fetch, run, verify", false, false, false, true},
		{"force re-installs when nix is present", true, false, true, true},
		{"disable_nix_install with nix missing: no fetch or run argv", false, true, false, false},
		{"disable_nix_install wins over force", true, true, true, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			leaf, exc, phaseLog := dryNixInstall(t)
			leaf.Machine.Bootstrap.DisableNixInstall = tt.disableNixInstall
			leaf.Machine.Bootstrap.ForceBootstrap = tt.force
			leaf.Machine.Bootstrap.PostBootstrapHooks = []attributes.HookCommand{"echo hook-ran"}
			leaf.Machine.MetaInspect.Store(&machine.MetaInspect{IsRoot: true, NixAvailable: tt.nixAvailable})

			require.NoError(t, Handler{}.RunPhase(exc, leaf))

			lines := nonEmptyCommandLines(t, phaseLog)

			// Hooks are user-declared and run in every case.
			assert.True(t, hasCommandContaining(lines, "echo hook-ran"),
				"post_bootstrap_hooks must run regardless of the install step")

			for _, step := range nixInstallSteps {
				assert.Equal(t, tt.wantInstall, hasCommandContaining(lines, step),
					"install step %q presence must match wantInstall", step)
			}
		})
	}
}

// RunPhase fails closed: a BootstrapMode with no registered bootstrap path
// (a future mode, or BootstrapNone reaching RunPhase) must error naming the
// mode instead of falling through to the NixOS/kexec branch.
func TestRunPhase_UnsupportedBootstrapModeFailsClosed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode installable.BootstrapMode
	}{
		{"future mode", installable.BootstrapMode("future-mode")},
		{"bootstrap-none", installable.BootstrapNone},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			leaf := newDiskoLeaf(t, true)
			leaf.Installable.Preset.Bootstrap = tt.mode

			exc, _ := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Bootstrap)

			err := Handler{}.RunPhase(exc, leaf)
			require.ErrorIs(t, err, ErrUnsupportedBootstrapMode)
			assert.Contains(t, err.Error(), `"`+string(tt.mode)+`"`,
				"the error must name the unknown mode")
		})
	}
}

// With MetaInspect nil or holding only the zero value atomicpointer.New
// leaves (nothing probed yet, e.g. the Inspect phase was skipped) the
// bootstrap must perform the full install: fetch, run and the verification
// probe, which refreshes MetaInspect.NixAvailable on top of the unprobed
// base.
func TestRunNixInstallBootstrap_NilMetaInspectPerformsInstall(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		meta *machine.MetaInspect
	}{
		{"nil metadata after inspect was skipped", nil},
		{"atomicpointer.New zero value", newMetaInspect()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			leaf, exc, phaseLog := dryNixInstall(t)
			leaf.Machine.MetaInspect.Store(tt.meta)

			require.NoError(t, runNixInstallBootstrap(exc, leaf.Machine))

			lines := nonEmptyCommandLines(t, phaseLog)
			for _, step := range nixInstallSteps {
				assert.True(t, hasCommandContaining(lines, step), "install step %q must be recorded", step)
			}

			assert.NotContains(t, strings.Join(lines, "\n"), "/tmp/panix-nix-installer")

			assert.True(t, leaf.Machine.MetaInspect.Load().NixAvailable,
				"verification must refresh MetaInspect.NixAvailable")
		})
	}
}
