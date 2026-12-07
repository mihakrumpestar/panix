package activate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spawnGate serializes executable writes against process spawns: a fork
// inherits open descriptors, so writing an activate script while another test
// spawns a process can leave the script open for writing in the child and make
// the immediate exec fail with ETXTBSY (text file busy).
var spawnGate sync.RWMutex

// withSpawn runs fn while no executable is being written, so a fork cannot
// inherit a writer's descriptor.
func withSpawn(fn func() error) error {
	spawnGate.RLock()
	defer spawnGate.RUnlock()

	return fn()
}

func realActivation(t *testing.T, mach *machine.Machine) (*executioner.Executioner, *phaselogs.PhaseLog) {
	t.Helper()

	return testutil.NewRealExecutioner(t, mach, phase.Activate)
}

// newHookTestFleetLeaf assembles a user-level installable whose activation
// script lives under the closure dir passed to executeActivation, so no
// sudo, profile or nix state is touched.
func newHookTestFleetLeaf(t *testing.T, profilePath string) *fleet.FleetLeaf {
	t.Helper()

	inst := &installable.Installable{
		Nix: *testutil.NewNixConfig(),
		Preset: installable.Preset{
			ProfilePath:           profilePath,
			ActivationPath:        "bin/activate",
			ActivationModes:       []string{"switch", "dry-activate"},
			NonMutatingModes:      []string{"dry-activate"},
			ActivationDefaultMode: "switch",
			IsSystemLevel:         new(false),
		},
		Name: "my-installable",
	}

	mach := newActivateMachine(t, true)
	mach.Name = stringbyte.StringByte("my-machine")
	mach.MetaInspect.Update(func(mi *machine.MetaInspect) {
		mi.Generations = &machine.Generations{Current: 42, Available: []uint{41, 42}}
	})

	return &fleet.FleetLeaf{Installable: inst, Machine: mach}
}

func runHookTestActivation(exc *executioner.Executioner, leaf *fleet.FleetLeaf, closure string, mode flags.ActivationMode) error {
	return withSpawn(func() error {
		return executeActivation(exc, mode, leaf, closure, &leaf.Installable.Nix)
	})
}

// writeActivateScript materializes closureDir/bin/activate writing a marker
// file before exiting with the given code.
func writeActivateScript(t *testing.T, closureDir string, exitCode int) {
	t.Helper()

	spawnGate.Lock()
	defer spawnGate.Unlock()

	binDir := filepath.Join(closureDir, "bin")
	require.NoError(t, os.MkdirAll(binDir, 0o750))

	script := fmt.Sprintf("#!/bin/sh\ntouch '%s'\nexit %d\n", filepath.Join(closureDir, "activated"), exitCode)
	// #nosec G306 -- the exec bit is required: the activation script must be runnable
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "activate"), []byte(script), 0o700))
}

func prepareHookTestActivation(t *testing.T, base string) (*fleet.FleetLeaf, string) {
	t.Helper()

	closure := filepath.Join(base, "closure")
	writeActivateScript(t, closure, 0)

	return newHookTestFleetLeaf(t, filepath.Join(base, "profile")), closure
}

// envDumpHook returns a hook command writing the PANIX_* hook environment to
// path, pipe-separated in the fixed envHooks order.
var envHookNames = []string{
	"PANIX_HOOK_PHASE",
	"PANIX_CLOSURE",
	"PANIX_PROFILE_PATH",
	"PANIX_PREV_GENERATION",
	"PANIX_ACTIVATION_MODE",
	"PANIX_INSTALLABLE",
	"PANIX_MACHINE",
}

func envDumpHook(path string) attributes.HookCommand {
	refs := make([]string, 0, len(envHookNames))
	for _, name := range envHookNames {
		refs = append(refs, `"$`+name+`"`)
	}

	return attributes.HookCommand(fmt.Sprintf("printf '%%s\\n' %s > '%s'", strings.Join(refs, " "), path))
}

func envDumpExpectation(profilePath, hookPhase, mode, closure string) string {
	values := []string{
		hookPhase,
		closure,
		profilePath,
		"42",
		mode,
		"my-installable",
		"my-machine",
	}

	return strings.Join(values, "\n") + "\n"
}

func readMarker(t *testing.T, path string) string {
	t.Helper()

	// #nosec G304 -- the path is a test-owned t.TempDir() path, not user input
	content, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(content)
}

func commandDescriptions(t *testing.T, phaseLog *phaselogs.PhaseLog) []string {
	t.Helper()

	var out []string

	for i := 0; ; i++ {
		logEntry, ok := phaseLog.CommandLogs.Get(i)
		if !ok {
			break
		}

		out = append(out, logEntry.Description)
	}

	return out
}

// Pre and post hooks run around a successful activation, each receiving the
// full PANIX_* environment; the phase field distinguishes them.
func TestExecuteActivation_HooksRunWithEnv(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	leaf, closure := prepareHookTestActivation(t, base)

	profilePath := filepath.Join(base, "profile")
	leaf.Machine.ActivationHooks = attributes.ActivationHooks{
		Pre:  []attributes.HookCommand{envDumpHook(filepath.Join(base, "pre-env"))},
		Post: []attributes.HookCommand{envDumpHook(filepath.Join(base, "post-env"))},
	}

	exc, phaseLog := realActivation(t, leaf.Machine)
	err := runHookTestActivation(exc, leaf, closure, flags.ActivationMode{})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(closure, "activated"), "activation must have run")
	assert.Equal(t, envDumpExpectation(profilePath, "pre", "switch", closure), readMarker(t, filepath.Join(base, "pre-env")))
	assert.Equal(t, envDumpExpectation(profilePath, "post", "switch", closure), readMarker(t, filepath.Join(base, "post-env")))

	descriptions := commandDescriptions(t, phaseLog)
	assert.Equal(t, []string{"pre activation hook 1", "activate", "post activation hook 1"}, descriptions,
		"hooks must wrap the activation in order")
}

// A failing pre hook fails the machine before activation: the activation
// never runs and the system stays untouched (no rollback either).
func TestExecuteActivation_PreHookFailurePreventsActivation(t *testing.T) {
	t.Parallel()

	leaf, closure := prepareHookTestActivation(t, t.TempDir())
	leaf.Machine.AutoRollback = true
	leaf.Machine.ActivationHooks = attributes.ActivationHooks{
		Pre: []attributes.HookCommand{"exit 1"},
	}

	exc, _ := realActivation(t, leaf.Machine)
	err := runHookTestActivation(exc, leaf, closure, flags.ActivationMode{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pre activation hooks failed")

	assert.NoFileExists(t, filepath.Join(closure, "activated"), "activation must be skipped")
}

func TestExecuteActivation_NonMutatingModeSkipsPostHooksAndRollback(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		exitCode int
	}{
		{"success skips post hooks", 0},
		{"failure skips rollback", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			closure := filepath.Join(base, "closure")
			writeActivateScript(t, closure, tt.exitCode)

			leaf := newHookTestFleetLeaf(t, filepath.Join(base, "profile"))
			leaf.Machine.AutoRollback = true
			leaf.Machine.ActivationHooks = attributes.ActivationHooks{
				Pre:  []attributes.HookCommand{"true"},
				Post: []attributes.HookCommand{"exit 1"},
			}

			exc, phaseLog := realActivation(t, leaf.Machine)
			err := runHookTestActivation(exc, leaf, closure, flags.ActivationMode{AllTypes: "dry-activate"})

			if tt.exitCode == 0 {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "activation failed")
				require.ErrorContains(t, err, "exit status 1")
			}

			assert.FileExists(t, filepath.Join(closure, "activated"), "activation must have run")
			assert.Equal(t, []string{"pre activation hook 1", "activate"}, commandDescriptions(t, phaseLog))
		})
	}
}

// A failing post hook fails the phase without rolling back the successful
// activation: the rollback path belongs to activation failures only.
func TestExecuteActivation_PostHookFailureFailsWithoutRollback(t *testing.T) {
	t.Parallel()

	leaf, closure := prepareHookTestActivation(t, t.TempDir())
	leaf.Machine.AutoRollback = true
	leaf.Machine.ActivationHooks = attributes.ActivationHooks{
		Post: []attributes.HookCommand{"exit 1"},
	}

	exc, phaseLog := realActivation(t, leaf.Machine)
	err := runHookTestActivation(exc, leaf, closure, flags.ActivationMode{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "post activation hooks failed")

	assert.FileExists(t, filepath.Join(closure, "activated"), "activation must have run before the post hook")

	for _, description := range commandDescriptions(t, phaseLog) {
		assert.NotContains(t, description, "find generation closure")
		assert.NotContains(t, description, "auto rollback")
	}
}

// Hooks belong to executeActivation only: during the auto-rollback the pre
// hooks do not run a second time and the post hooks never run, even though
// the rollback activation itself succeeds.
func TestExecuteActivation_HooksNotTriggeredDuringRollback(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	failingClosure := filepath.Join(base, "failing-closure")
	writeActivateScript(t, failingClosure, 1)

	rollbackClosure := filepath.Join(base, "rollback-closure")
	writeActivateScript(t, rollbackClosure, 0)

	profilePath := filepath.Join(base, "profile")
	require.NoError(t, os.Symlink(rollbackClosure, profilePath+"-42-link"))

	leaf := newHookTestFleetLeaf(t, profilePath)
	leaf.Machine.AutoRollback = true

	preRuns := filepath.Join(base, "pre-runs")
	leaf.Machine.ActivationHooks = attributes.ActivationHooks{
		Pre:  []attributes.HookCommand{attributes.HookCommand(fmt.Sprintf("echo pre >> '%s'", preRuns))},
		Post: []attributes.HookCommand{attributes.HookCommand(fmt.Sprintf("touch '%s'", filepath.Join(base, "post-ran")))},
	}

	exc, phaseLog := realActivation(t, leaf.Machine)
	err := runHookTestActivation(exc, leaf, failingClosure, flags.ActivationMode{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auto-rollback succeeded", "the rollback activation must succeed")
	assert.Contains(t, err.Error(), "exit status 1", "the original activation failure must be retained")
	assert.FileExists(t, filepath.Join(rollbackClosure, "activated"), "roll back to the generation recorded by Inspect")

	assert.Equal(t, "pre\n", readMarker(t, preRuns), "pre hooks must run exactly once, not during rollback")
	assert.NoFileExists(t, filepath.Join(base, "post-ran"), "post hooks must not run after a failed activation")
	assert.Contains(t, commandDescriptions(t, phaseLog), "find generation closure", "rollback must have run")
}

func TestExecuteActivation_PackageProbeFailureSkipsRollback(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	leaf := newHookTestFleetLeaf(t, filepath.Join(base, "profile"))
	leaf.Machine.AutoRollback = true
	leaf.Installable.Preset.ActivationPath = ""
	leaf.Installable.Preset.SetProfile = new(true)
	leaf.Installable.Nix.ProfileAddEnv = map[string]string{"PATH": t.TempDir()} // No nix on the target PATH.
	leaf.Installable.Nix.NixEnvCommand = []string{"/bin/sh", "-c", "exit 1"}    // Never touch a real profile.

	exc, phaseLog := realActivation(t, leaf.Machine)
	err := runHookTestActivation(exc, leaf, filepath.Join(base, "closure"), flags.ActivationMode{})
	require.ErrorContains(t, err, "nix.profile_add_command")

	lines := testutil.CommandLines(t, phaseLog)
	require.Len(t, lines, 1, "failed probe must not set the profile, install, or roll back")
	assert.Contains(t, lines[0], " nix --version")
}

// Dry-run logs the hook steps around the activation without executing
// anything: the hooks write marker files a real run would leave behind.
func TestExecuteActivation_DryRunLogsHooksWithoutExecuting(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	leaf, closure := prepareHookTestActivation(t, base)
	leaf.Machine.ActivationHooks = attributes.ActivationHooks{
		Pre:  []attributes.HookCommand{attributes.HookCommand(fmt.Sprintf("touch '%s'", filepath.Join(base, "pre-ran")))},
		Post: []attributes.HookCommand{attributes.HookCommand(fmt.Sprintf("touch '%s'", filepath.Join(base, "post-ran")))},
	}

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Activate)
	err := runHookTestActivation(exc, leaf, closure, flags.ActivationMode{})
	require.NoError(t, err)

	assert.Equal(t, []string{"pre activation hook 1", "activate", "post activation hook 1"}, commandDescriptions(t, phaseLog))
	assert.NoFileExists(t, filepath.Join(base, "pre-ran"), "dry-run must not execute the pre hook")
	assert.NoFileExists(t, filepath.Join(base, "post-ran"), "dry-run must not execute the post hook")
	assert.NoFileExists(t, filepath.Join(closure, "activated"), "dry-run must not execute the activation")
}
