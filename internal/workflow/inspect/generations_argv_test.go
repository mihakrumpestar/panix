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
			name:        "stock command runs directly",
			wantCommand: "env NIX_PAGER=cat nix-env --profile /nix/var/nix/profiles/system --list-generations",
		},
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

			commandLog, ok := phaseLog.CommandLogs.Get(0)
			require.True(t, ok)
			assert.Empty(t, strings.TrimSpace(commandLog.Output.String()))
			assert.Len(t, testutil.CommandLines(t, phaseLog), 2)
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

	dir := t.TempDir()
	notADir := filepath.Join(dir, "file")
	dangling := filepath.Join(dir, "dangling")

	require.NoError(t, os.WriteFile(notADir, nil, 0o600))
	require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), dangling))

	for name, ancestor := range map[string]string{"not a directory": notADir, "dangling symlink": dangling} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)
			profile := filepath.Join(ancestor, "profiles", "home-manager")
			require.Error(t, readTestGenerations(exc, mach, profile, testutil.NewNixConfig()))

			commandLog, ok := phaseLog.CommandLogs.Get(0)
			require.True(t, ok)
			assert.NotEmpty(t, strings.TrimSpace(commandLog.Output.String()))
			assert.Len(t, testutil.CommandLines(t, phaseLog), 2)
		})
	}
}

// A profile with no current link can still have rollback generations.
func TestReadGenerations_ListsHistoryWithoutCurrentLink(t *testing.T) {
	t.Parallel()

	_, err := exec.LookPath("nix-env")
	if err != nil {
		t.Skip("nix-env is not on PATH")
	}

	dir := t.TempDir()
	profile := filepath.Join(dir, "home manager's profile")
	require.NoError(t, os.Symlink(t.TempDir(), profile+"-2-link"))

	for name, target := range map[string]string{
		"canonical":      profile,
		"parent segment": dir + "/missing/../home manager's profile",
		"trailing slash": profile + "/",
		"trailing dot":   profile + "/.",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)
			require.NoError(t, readTestGenerations(exc, mach, target, testutil.NewNixConfig()))

			gens := mach.MetaInspect.Load().Generations
			require.NotNil(t, gens)
			assert.Equal(t, []uint{2}, gens.Available)
			assert.Len(t, testutil.CommandLines(t, phaseLog), 1)
		})
	}
}

func TestReadGenerations_LocalHomePrefix(t *testing.T) {
	_, err := exec.LookPath("nix-env")
	if err != nil {
		t.Skip("nix-env is not on PATH")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	profile := filepath.Join(home, "profiles with spaces", "home-manager")
	require.NoError(t, os.Mkdir(filepath.Dir(profile), 0o700))
	require.NoError(t, os.Symlink(t.TempDir(), profile+"-7-link"))
	require.NoError(t, os.Symlink(filepath.Base(profile)+"-7-link", profile))

	mach := newSkipTestMachine(t, false, "")
	exc, phaseLog := realInspectExecutioner(t, mach)
	require.NoError(t, readTestGenerations(exc, mach, "~/profiles with spaces/home-manager", testutil.NewNixConfig()))

	gens := mach.MetaInspect.Load().Generations
	require.NotNil(t, gens)
	assert.Equal(t, uint(7), gens.Current)
	assert.Equal(t, []string{"env NIX_PAGER=cat nix-env --profile " + profile + " --list-generations"}, testutil.CommandLines(t, phaseLog))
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

//nolint:paralleltest // The subtests share the stub executable on PATH.
func TestReadGenerations_NixEnvFailureWithExistingParent(t *testing.T) {
	stubExecutables(t, map[string]string{
		"nix-env": "#!/bin/sh\nprintf '%s\\n' 'store unavailable' >&2\nexit 1\n",
	})
	profile := filepath.Join(t.TempDir(), "system")

	for _, tt := range []struct {
		name        string
		flags       []string
		wantFailure bool
	}{
		{name: "stock preserves real failure", wantFailure: true},
		{name: "overridden flags keep legacy tolerance", flags: []string{"--list-generations", "--profile", "$PANIX_PROFILE_PATH"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mach := newSkipTestMachine(t, false, "")
			exc, phaseLog := realInspectExecutioner(t, mach)

			nixCfg := testutil.NewNixConfig()
			if tt.flags != nil {
				nixCfg.NixEnvListGenerationsDefaultFlags = tt.flags
			}

			err := readTestGenerations(exc, mach, profile, nixCfg)
			if !tt.wantFailure {
				require.NoError(t, err)
				assert.Len(t, testutil.CommandLines(t, phaseLog), 1)

				return
			}

			require.ErrorContains(t, err, "exit status 1")
			assert.Len(t, testutil.CommandLines(t, phaseLog), 2)

			log, ok := phaseLog.CommandLogs.Get(0)
			require.True(t, ok)
			assert.Contains(t, log.Output.String(), "store unavailable")
		})
	}
}

func TestReadGenerations_MissingNixEnv(t *testing.T) {
	dir := t.TempDir()

	for _, name := range []string{"env", "sh"} {
		bin, err := exec.LookPath(name)
		require.NoError(t, err)
		require.NoError(t, os.Symlink(bin, filepath.Join(dir, name)))
	}

	t.Setenv("PATH", dir)
	profile := filepath.Join(dir, "system")

	for _, nixPresent := range []bool{false, true} {
		if nixPresent {
			require.NoError(t, os.Symlink(filepath.Join(dir, "sh"), filepath.Join(dir, "nix")))
		}

		mach := newSkipTestMachine(t, false, "")
		exc, phaseLog := realInspectExecutioner(t, mach)

		err := readTestGenerations(exc, mach, profile, testutil.NewNixConfig())

		assert.Len(t, testutil.CommandLines(t, phaseLog), 2)

		if nixPresent {
			require.ErrorContains(t, err, "exit status 127")
		} else {
			require.NoError(t, err)
			assert.Nil(t, mach.MetaInspect.Load().Generations)
		}
	}
}

func TestReadGenerations_ProbeUsesListingUser(t *testing.T) {
	const profile = "~/profiles/home-manager"

	controllerHome, targetHome := t.TempDir(), t.TempDir()
	t.Setenv("HOME", controllerHome)
	t.Setenv("PANIX_TEST_TARGET_HOME", targetHome)
	require.NoError(t, os.Mkdir(filepath.Join(controllerHome, "profiles"), 0o700))

	stubExecutables(t, map[string]string{
		"su": `#!/bin/sh
[ "$1:$2:$3" = "-l:fixture-user:-c" ] || exit 19
export HOME="$PANIX_TEST_TARGET_HOME"
exec sh -c "$4"
`,
		"nix-env": `#!/bin/sh
[ "$2" = "$PANIX_TEST_TARGET_HOME/profiles/home-manager" ] || exit 19
printf '%s\n' 'no profile directory' >&2
exit 1
`,
	})

	mach := newSkipTestMachine(t, false, "")
	exc, phaseLog := realInspectExecutioner(t, mach)

	require.NoError(t, readGenerations(exc, mach, installable.Preset{ProfilePath: profile}, profile, "fixture-user", testutil.NewNixConfig()))
	lines := testutil.CommandLines(t, phaseLog)
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], "'nix-env' '--profile' ~/profiles/home-manager '--list-generations'")
	assert.True(t, strings.HasPrefix(lines[1], "su -l fixture-user -c "))

	log, ok := phaseLog.CommandLogs.Get(0)
	require.True(t, ok)
	assert.Empty(t, log.Output.String())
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
