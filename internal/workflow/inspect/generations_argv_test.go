package inspect

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSystemProfile = "/nix/var/nix/profiles/system"

func readTestGenerations(exc *executioner.Executioner, mach *machine.Machine, profile string, nixCfg *nix.NixConfig) error {
	return readGenerations(exc, mach, installable.Preset{ProfilePath: profile}, profile, "", nixCfg)
}

// Prefix and flag overrides keep the inline pager guard. An unavailable
// variable is rejected before a half-expanded command can run.
func TestReadGenerations_Overrides(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		command     []string
		flags       []string
		wantCommand string
	}{
		{
			name: "configured command prefix", command: []string{"/run/wrappers/bin/nix-env"},
			wantCommand: "env NIX_PAGER=cat /run/wrappers/bin/nix-env --profile /nix/var/nix/profiles/system --list-generations",
		},
		{
			name: "reordered default flags", flags: []string{"--list-generations", "--profile", "$PANIX_PROFILE_PATH"},
			wantCommand: "env NIX_PAGER=cat nix-env --list-generations --profile /nix/var/nix/profiles/system",
		},
		{name: "unavailable variable", flags: []string{"--profile", "$PANIX_STORE_URL"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

			nixCfg := testutil.NewNixConfig()
			if tt.command != nil {
				nixCfg.NixEnvCommand = tt.command
			}

			if tt.flags != nil {
				nixCfg.NixEnvListGenerationsDefaultFlags = tt.flags
			}

			err := readTestGenerations(exc, mach, testSystemProfile, nixCfg)
			if tt.wantCommand == "" {
				require.ErrorContains(t, err, "nix_env_list_generations_default_flags")
				require.ErrorContains(t, err, "PANIX_STORE_URL")
				assert.Empty(t, testutil.CommandLines(t, phaseLog))

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantCommand, testutil.LastCommandLine(t, phaseLog))
		})
	}
}

// The built-in nix-env must keep both the profile operand and the listing
// operation: dropping the profile reads the default profile, and dropping the
// operation exits without a generation list, which silently disables
// auto-rollback. A replacement command owns its own argv.
func TestGenerationsArgv_RequiresBuiltinOperands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		command []string
		flags   []string
		wantErr string
	}{
		{
			name:  "built-in keeps both operands",
			flags: []string{"--profile", "$PANIX_PROFILE_PATH", "--list-generations"},
		},
		{
			name:    "built-in -G switches generations, not lists them",
			flags:   []string{"--profile", "$PANIX_PROFILE_PATH", "-G"},
			wantErr: "dropped --list-generations",
		},
		{
			name:    "built-in without the profile",
			flags:   []string{"--list-generations"},
			wantErr: "nix_env_list_generations_default_flags dropped $PANIX_PROFILE_PATH",
		},
		{
			name:    "built-in without the operation",
			flags:   []string{"--profile", "$PANIX_PROFILE_PATH"},
			wantErr: "dropped --list-generations",
		},
		{
			name:    "replacement command owns its list",
			command: []string{"my-env"},
			flags:   []string{"--show"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			nixCfg := testutil.NewNixConfig()
			if tt.command != nil {
				nixCfg.NixEnvCommand = tt.command
			}

			nixCfg.NixEnvListGenerationsDefaultFlags = tt.flags

			_, err := generationsArgv(
				newSkipTestMachine(t, false, ""),
				installable.Preset{ProfilePath: testSystemProfile},
				testSystemProfile,
				"",
				nixCfg,
			)

			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

// A first deployment can have no profile directory yet. Listing it must not
// put a lock-file error in the command log.
func TestReadGenerations_FreshProfileIsQuiet(t *testing.T) {
	t.Parallel()

	_, err := exec.LookPath("nix-env")
	if err != nil {
		t.Skip("nix-env is not on PATH")
	}

	for name, prefix := range map[string]string{"plain": "", "parent segment": "present/../"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)
			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, "present"), 0o700))
			profile := dir + "/" + prefix + "new state/profiles/home-manager"
			nixCfg := testutil.NewNixConfig()

			require.NoError(t, readTestGenerations(exc, mach, profile, nixCfg))

			commandLog, ok := phaseLog.CommandLogs.Last()
			require.True(t, ok)
			assert.Empty(t, strings.TrimSpace(commandLog.Output.String()))
			assert.Nil(t, mach.MetaInspect.Load().Generations)
			assert.NoDirExists(t, filepath.Join(dir, "new state", "profiles"))
		})
	}
}

func TestReadGenerations_InvalidProfileDirectoryFails(t *testing.T) {
	t.Parallel()

	_, err := exec.LookPath("nix-env")
	if err != nil {
		t.Skip("nix-env is not on PATH")
	}

	mach := newSkipTestMachine(t, false, "")
	exc, phaseLog := realInspectExecutioner(t, mach)
	notADir := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(notADir, nil, 0o600))
	profile := filepath.Join(notADir, "profiles", "home-manager")
	nixCfg := testutil.NewNixConfig()

	require.Error(t, readTestGenerations(exc, mach, profile, nixCfg))

	commandLog, ok := phaseLog.CommandLogs.Last()
	require.True(t, ok)
	assert.NotEmpty(t, strings.TrimSpace(commandLog.Output.String()))
}

// A profile with no current link can still have rollback generations.
func TestReadGenerations_ListsHistoryWithoutCurrentLink(t *testing.T) {
	t.Parallel()

	_, err := exec.LookPath("nix-env")
	if err != nil {
		t.Skip("nix-env is not on PATH")
	}

	mach := newSkipTestMachine(t, false, "")
	exc, _ := realInspectExecutioner(t, mach)
	dir := t.TempDir()
	profile := filepath.Join(dir, "home manager's profile")
	require.NoError(t, os.Symlink(t.TempDir(), profile+"-2-link"))

	nixCfg := testutil.NewNixConfig()

	// nix-env cancels these segments before checking the filesystem.
	require.NoError(t, readTestGenerations(exc, mach, dir+"/missing/../home manager's profile", nixCfg))

	gens := mach.MetaInspect.Load().Generations
	require.NotNil(t, gens)
	assert.Equal(t, []uint{2}, gens.Available)
}

// A replacement command failure or non-empty unparseable output must not
// silently disable auto-rollback. Empty output from a fresh profile is valid.
func TestReadGenerations_ReplacementResults(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		command []string
		wantErr string
		want    *machine.Generations
	}{
		{"exit 1 is an error", []string{"sh", "-c", "exit 1"}, "exit status 1", nil},
		{"unparseable", []string{"sh", "-c", "echo 'not a generation list'"}, "no parseable generations", nil},
		{"empty profile", []string{"true"}, "", nil},
		{
			"list with a current generation",
			[]string{"sh", "-c", `printf '1   2026-08-01 15:00:44\n2   2026-08-01 15:10:22   (current)\n'`},
			"", &machine.Generations{Current: 2, Available: []uint{1, 2}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			nixCfg := testutil.NewNixConfig()
			nixCfg.NixEnvCommand = tt.command
			exc, _ := realInspectExecutioner(t, mach)

			err := readTestGenerations(exc, mach, testSystemProfile, nixCfg)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}

			meta := mach.MetaInspect.Load()
			assert.Equal(t, tt.want, meta.Generations)

			if tt.want != nil {
				assert.Equal(t, "2026-08-01 15:10:22", meta.Date.String())
			}
		})
	}
}

func TestReadGenerations_ExecArgv(t *testing.T) {
	const profile = "/path with spaces/profile"

	stubExecutables(t, map[string]string{
		"nix-env": "#!/bin/sh\nprintf '%s\\n' \"$NIX_PAGER\" \"$@\" > \"$PANIX_RECORDED\"\n",
	})
	recorded := filepath.Join(t.TempDir(), "argv")
	t.Setenv("PANIX_RECORDED", recorded)

	mach := newSkipTestMachine(t, false, "")
	exc, _ := realInspectExecutioner(t, mach)
	nixCfg := testutil.NewNixConfig()
	nixCfg.NixEnvListGenerationsDefaultFlags = []string{"--list-generations", "--profile", "$PANIX_PROFILE_PATH"}

	require.NoError(t, readTestGenerations(exc, mach, profile, nixCfg))

	bytes, err := os.ReadFile(recorded) //nolint:gosec // test-owned capture file
	require.NoError(t, err)
	assert.Equal(t, "cat\n--list-generations\n--profile\n"+profile+"\n", string(bytes))
}
