package phaseops

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dryActivation(t *testing.T, isRoot bool) (*machine.Machine, *executioner.Executioner, *phaselogs.PhaseLog, *nix.NixConfig) {
	t.Helper()

	mach := newLocalTransferMachine(t, isRoot)
	exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Activate)

	return mach, exc, phaseLog, testutil.NewNixConfig()
}

const compositionClosure = "/nix/store/abc-closure"

// TestActivate_Composition pins that the deploy commands (profile set,
// activation script) ride inside WrapAsTargetUser, each argv shaped by preset
// level and target user: the unit-level net for what e2e covers under QEMU.
func TestActivate_Composition(t *testing.T) {
	t.Parallel()

	// Preset shapes per the built-ins: nixos is system-level profile-setting
	// switch-to-configuration; home-manager is user-level activation that
	// tracks the profile without setting it.

	for _, tt := range activateCompositionCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, tt.isRoot)

			require.NoError(t, Activate(exc, mach, tt.preset, compositionClosure, "switch", tt.targetUser, nixCfg, nixver.FlavorNix))
			assert.Equal(t, tt.wantLines, testutil.CommandLines(t, phaseLog))

			activation, ok := phaseLog.CommandLogs.Last()
			require.True(t, ok)
			assert.Equal(t, "activating", activation.StatusIfRunning)
			assert.Equal(t, "activation failed", activation.StatusIfFailed)
		})
	}
}

// TestActivate_SuEnvRedactedInCommandLog pins the display redaction for the
// package activation: secret token values inside the joined `su -c`
// string must never reach the command log.
func TestActivate_SuEnvRedactedInCommandLog(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.Env = map[string]string{"NIX_CONFIG": "access-tokens=SUPERSECRET"}

	// With no ActivationPath, activation injects the nix env pair before
	// asUser joins the argv.
	preset := systemPackageCompositionPreset()

	require.NoError(t, Activate(exc, mach, preset, compositionClosure, "switch", "bob", nixCfg, nixver.FlavorNix))

	lines := testutil.CommandLines(t, phaseLog)
	require.NotEmpty(t, lines)

	joined := strings.Join(lines, "\n")
	assert.NotContains(t, joined, "SUPERSECRET", "secret values inside su -c must be redacted")
	assert.Contains(t, joined, "su -l bob -c")
	assert.Contains(t, joined, "'env' 'NIX_CONFIG=access-tokens=***'")
}

// TestActivate_ProfileSkipModes pins that profile-skipping modes leave the
// profile untouched even if the activation itself mutates the system.
func TestActivate_ProfileSkipModes(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	preset := nixosCompositionPreset()
	preset.ProfileSkipModes = []string{"test", "dry-activate"}
	preset.NonMutatingModes = []string{"dry-activate"}

	require.NoError(t, Activate(exc, mach, preset, compositionClosure, "test", "", nixCfg, nixver.FlavorNix))

	lines := testutil.CommandLines(t, phaseLog)
	require.Len(t, lines, 1, "profile set must be skipped for test mode")
	assert.Equal(t, "/nix/store/abc-closure/bin/switch-to-configuration test", lines[0])
}

var activateCompositionCases = []struct {
	name       string
	isRoot     bool
	preset     installable.Preset
	targetUser string
	wantLines  []string
}{
	{
		name:   "nixos, root SSH, no target user: sudo-less profile set + activation",
		isRoot: true,
		preset: nixosCompositionPreset(),
		wantLines: []string{
			"nix-env --profile /nix/var/nix/profiles/system --set /nix/store/abc-closure",
			"/nix/store/abc-closure/bin/switch-to-configuration switch",
		},
	},
	{
		name:       "nixos, root SSH, target user bob: profile set and activation inside su -l with inner sudo",
		isRoot:     true,
		preset:     nixosCompositionPreset(),
		targetUser: "bob",
		wantLines: []string{
			`su -l bob -c XDG_RUNTIME_DIR=/run/user/$(id -u) 'sudo' 'nix-env' '--profile' '/nix/var/nix/profiles/system' '--set' '/nix/store/abc-closure'`,
			`su -l bob -c XDG_RUNTIME_DIR=/run/user/$(id -u) 'sudo' '/nix/store/abc-closure/bin/switch-to-configuration' 'switch'`,
		},
	},
	{
		name:       "home-manager shape, root SSH, target user alice: profile NOT set (SetProfile nil), activation inside su -l without sudo",
		isRoot:     true,
		preset:     homeCompositionPreset(),
		targetUser: "alice",
		wantLines: []string{
			`su -l alice -c XDG_RUNTIME_DIR=/run/user/$(id -u) '/nix/store/abc-closure/activate'`,
		},
	},
}

// nixosCompositionPreset is the system-level nixos shape: profile set plus a
// mode-bearing switch-to-configuration activation path.
func nixosCompositionPreset() installable.Preset {
	return installable.Preset{
		ProfilePath:           "/nix/var/nix/profiles/system",
		SetProfile:            new(true),
		IsSystemLevel:         new(true),
		ActivationPath:        "bin/switch-to-configuration",
		ActivationModes:       []string{"switch", "boot", "test", "dry-activate"},
		ActivationDefaultMode: "switch",
	}
}

// homeCompositionPreset is the user-level home-manager shape: a tilde profile
// without setting, activation via the package path.
func homeCompositionPreset() installable.Preset {
	return installable.Preset{
		ProfilePath:    "~/.local/state/nix/profiles/home-manager",
		IsSystemLevel:  new(false),
		ActivationPath: "activate",
	}
}

func systemPackageCompositionPreset() installable.Preset {
	return installable.Preset{
		ProfilePath:   "/nix/var/nix/profiles/system",
		SetProfile:    new(true),
		IsSystemLevel: new(true),
	}
}

// TestActivate_CommandOverrides verifies the activation-side nix invocations
// honor their command prefixes: profile set (nix-env) and package install
// (nix profile add).
func TestActivate_CommandOverrides(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixEnvCommand = []string{"/run/wrappers/bin/nix-env"}
	nixCfg.ProfileAddCommand = []string{"/run/wrappers/bin/nix", "profile", "add"}

	require.NoError(t, Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg, nixver.FlavorNix))

	assert.Equal(t, []string{
		"/run/wrappers/bin/nix-env --profile /nix/var/nix/profiles/system --set /nix/store/abc-closure",
		"/run/wrappers/bin/nix profile add --extra-experimental-features nix-command flakes /nix/store/abc-closure",
	}, testutil.CommandLines(t, phaseLog))
}

// Invoke a stub executable so the check observes the actual argv for each
// flavor, including the space inside the one features argument.
//
//nolint:paralleltest // stubCommandArgv uses t.Setenv to isolate PATH.
func TestActivate_StockProfileCommandByFlavor(t *testing.T) {
	recorded := stubCommandArgv(t, "nix", "")
	mach := newLocalTransferMachine(t, true)
	nixCfg := testutil.NewNixConfig()

	for _, tt := range []struct {
		flavor     nixver.Flavor
		subcommand string
	}{
		{nixver.FlavorNix, "add"},
		{nixver.FlavorLix, "install"},
	} {
		exc, phaseLog := realExecutionerFor(t, mach)
		require.NoError(t, Activate(exc, mach, installable.Preset{}, compositionClosure, "", "", nixCfg, tt.flavor))
		assert.Equal(t, []string{
			"profile", tt.subcommand, "--extra-experimental-features", "nix-command flakes", compositionClosure,
		}, readStubArgv(t, recorded))

		activation, ok := phaseLog.CommandLogs.Last()
		require.True(t, ok)
		assert.Equal(t, "installing package", activation.StatusIfRunning)
		assert.Equal(t, "package installation failed", activation.StatusIfFailed)
	}
}

func TestActivate_PackageEnvIsPassedInsideUserWrap(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	suArgv := recordPhaseTestCommand(t, bin, "su", `exec /bin/sh -c "$4"`+"\n")
	writePhaseTestCommand(t, filepath.Join(bin, "sudo"), "unset PANIX_TEST\nexec \"$@\"\n")
	writePhaseTestCommand(t, filepath.Join(bin, "env"), "export \"$1\"\nshift\nexec \"$@\"\n")
	writePhaseTestCommand(t, filepath.Join(bin, "id"), "echo 1234\n")
	nixArgv := recordPhaseTestCommand(t, bin, "nix", `printf '%s' "$PANIX_TEST" > "$0.env"`+"\n")

	mach := newLocalTransferMachine(t, true)
	exc, _ := realExecutionerFor(t, mach)
	nixCfg := testutil.NewNixConfig()
	nixCfg.Env = map[string]string{"PANIX_TEST": "global"}
	nixCfg.ProfileAddEnv = map[string]string{"PANIX_TEST": "profile value"}
	preset := installable.Preset{IsSystemLevel: new(true)}

	require.NoError(t, Activate(exc, mach, preset, compositionClosure, "", "bob", nixCfg, nixver.FlavorNix))

	assert.Equal(t, []string{"-l", "bob", "-c",
		`XDG_RUNTIME_DIR=/run/user/$(id -u) 'sudo' 'env' 'PANIX_TEST=profile value' 'nix' 'profile' 'add' ` +
			`'--extra-experimental-features' 'nix-command flakes' '/nix/store/abc-closure'`,
	}, readStubArgv(t, suArgv))
	assert.Equal(t, []string{"profile", "add", "--extra-experimental-features", "nix-command flakes", compositionClosure},
		readStubArgv(t, nixArgv))
	assert.Equal(t, "profile value", readPhaseTestFile(t, filepath.Join(bin, "nix.env")))
}

// TestActivate_DefaultFlagOverrides pins that the operands panix would otherwise
// hardcode come from the configured flag lists: a replacement tool can reorder
// or decorate them, while $PANIX_PROFILE_PATH and $PANIX_CLOSURE still carry the
// values.
func TestActivate_DefaultFlagOverrides(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		preset    installable.Preset
		configure func(*nix.NixConfig)
		wantLines []string
	}{
		{
			name:   "profile set reordered with an extra flag",
			preset: nixosCompositionPreset(),
			configure: func(cfg *nix.NixConfig) {
				cfg.NixEnvSetDefaultFlags = []string{"--set", "$PANIX_CLOSURE", "--profile", "$PANIX_PROFILE_PATH", "--keep-going"}
			},
			wantLines: []string{
				"nix-env --set /nix/store/abc-closure --profile /nix/var/nix/profiles/system --keep-going",
				"/nix/store/abc-closure/bin/switch-to-configuration switch",
			},
		},
		{
			name: "package install keeps the closure with a priority operand",
			preset: installable.Preset{
				IsSystemLevel: new(true),
			},
			configure: func(cfg *nix.NixConfig) {
				cfg.ProfileAddDefaultFlags = []string{"--priority", "10", "${PANIX_CLOSURE}"}
			},
			wantLines: []string{
				"nix profile add --extra-experimental-features nix-command flakes --priority 10 /nix/store/abc-closure",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, true)
			tt.configure(nixCfg)

			require.NoError(t, Activate(
				exc, mach, tt.preset, compositionClosure, "switch", "", nixCfg, nixver.FlavorNix))

			assert.Equal(t, tt.wantLines, testutil.CommandLines(t, phaseLog))
		})
	}
}

// An explicit [] is taken as written, and the built-in commands refuse a list
// that dropped an operand they need instead of acting on a default profile or
// installing the working directory's package.
func TestActivate_DroppedOperandsFail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		preset    installable.Preset
		configure func(*nix.NixConfig)
		wantErr   string
	}{
		{
			name: "nix-env set without the profile",
			preset: installable.Preset{
				ProfilePath: "/nix/var/nix/profiles/system",
				SetProfile:  new(true),
			},
			configure: func(cfg *nix.NixConfig) {
				cfg.NixEnvSetDefaultFlags = []string{"--set", "$PANIX_CLOSURE"}
			},
			wantErr: "nix_env_set_default_flags dropped $PANIX_PROFILE_PATH",
		},
		{
			name: "nix-env set without the closure",
			preset: installable.Preset{
				ProfilePath: "/nix/var/nix/profiles/system",
				SetProfile:  new(true),
			},
			configure: func(cfg *nix.NixConfig) {
				cfg.NixEnvSetDefaultFlags = []string{"--profile", "$PANIX_PROFILE_PATH"}
			},
			wantErr: "nix_env_set_default_flags dropped $PANIX_CLOSURE",
		},
		{
			name:   "package install without the closure",
			preset: installable.Preset{IsSystemLevel: new(true)},
			configure: func(cfg *nix.NixConfig) {
				cfg.ProfileAddDefaultFlags = []string{"--priority", "10"}
			},
			wantErr: "profile_add_default_flags dropped $PANIX_CLOSURE",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach, exc, phaseLog, nixCfg := dryActivation(t, true)
			tt.configure(nixCfg)

			err := Activate(exc, mach, tt.preset, compositionClosure, "switch", "", nixCfg, nixver.FlavorNix)

			require.ErrorContains(t, err, tt.wantErr)
			assert.Empty(t, testutil.CommandLines(t, phaseLog), "the refused step must not run")
		})
	}
}

// An explicit [] stays valid for a replacement command: panix does not inject
// operands into a tool it did not choose.
func TestActivate_EmptyFlagListRunsReplacementCommand(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixEnvCommand = []string{"my-nix-env"}
	nixCfg.NixEnvSetDefaultFlags = []string{}

	require.NoError(t, Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg, nixver.FlavorNix))

	lines := testutil.CommandLines(t, phaseLog)
	require.NotEmpty(t, lines)
	assert.Equal(t, "my-nix-env", lines[0], "an explicit [] must not be replaced by the built-in operands")
}

// A flag list referencing a value the step does not supply fails the step with
// an error naming the field, rather than running a partially expanded command.
func TestActivate_UnavailableRuntimeVariableFails(t *testing.T) {
	t.Parallel()

	mach, exc, phaseLog, nixCfg := dryActivation(t, true)
	nixCfg.NixEnvSetDefaultFlags = []string{"--set", "$PANIX_STORE_URL"}

	err := Activate(exc, mach, systemPackageCompositionPreset(), compositionClosure, "switch", "", nixCfg, nixver.FlavorNix)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "nix_env_set_default_flags")
	assert.Contains(t, err.Error(), "PANIX_STORE_URL")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}
