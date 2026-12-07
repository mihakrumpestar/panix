package phaseops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // The subtests share the fixture and its process-wide cache environment.
func TestBuildAndCopyUseNamedBuilder(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config := filepath.Join(t.TempDir(), "shared ssh_config")
	require.NoError(t, os.WriteFile(config, []byte(
		"Host app\n HostName 192.0.2.11\n ProxyJump app-bastion\n"+
			"Host z-builder\n HostName 192.0.2.10\n User builder\n Port 2222\n ProxyJump build-bastion\n",
	), 0o600))
	t.Setenv("NIX_SSHOPTS", "-F "+shellquote.Quote(config)+" -o ServerAliveInterval=10")

	recorded, info := stubDetectedNix(t, `printf '%s' "$NIX_SSHOPTS" > "$0.env"`+"\n"+recordedNixBuildBody())
	envPath := strings.TrimSuffix(recorded, ".argv") + ".env"

	leaf := namedBuilderTestLeaf(t, info)
	leaf.Installable.Nix.BuildEnv = map[string]string{"NIX_SSHOPTS": "-o ServerAliveInterval=30"}
	leaf.Installable.Nix.CopyEnv = map[string]string{"NIX_SSHOPTS": "  -o 'ServerAliveInterval=30' "}

	buildExec, buildLog := realExecutionerFor(t, leaf.Machine)
	built, err := BuildInstallable(buildExec, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)

	buildLine := testutil.LastCommandLine(t, buildLog)
	assert.Contains(t, buildLine, "--store ssh-ng://z-builder")
	assert.NotContains(t, buildLine, "NIX_SSHOPTS")
	buildEnv := readPhaseTestFile(t, envPath)
	assert.Equal(t, "-o ServerAliveInterval=30 -F "+shellquote.Quote(config)+" -o StrictHostKeyChecking=accept-new", buildEnv)
	assert.NotContains(t, buildLine, config)
	assert.Equal(t, "ssh-ng://z-builder", built.StoreURL)
	assert.Equal(t, recordedBuildClosure, built.Closure)
	assert.Equal(t, []string{
		"build", "--eval-store", "auto", "--store", built.StoreURL, "--option", "builders", "",
		"--extra-experimental-features", "nix-command flakes",
		"--no-link", "--print-out-paths", "--keep-going", "flake#attr",
	}, readStubArgv(t, recorded))

	snapshot, err := json.Marshal(built)
	require.NoError(t, err)
	assert.JSONEq(t, `{"closure":"`+recordedBuildClosure+`"}`, string(snapshot))

	leaf.Installable.Preset.Bootstrap = installable.BootstrapNixOS

	for _, tt := range []struct{ name, futureStoreQuery string }{
		{"installer tool goes to the live store", ""},
		{"system closure goes to the future root", "?remote-store=local?root=/mnt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			copyExec, copyLog := realExecutionerFor(t, leaf.Machine)
			require.NoError(t, CopyClosure(copyExec, leaf, built, tt.futureStoreQuery != ""))

			assert.Equal(t, []string{
				"copy", "--from", built.StoreURL, "--to", "ssh-ng://app" + tt.futureStoreQuery,
				"--extra-experimental-features", "nix-command flakes", "--no-check-sigs", recordedBuildClosure,
			}, readStubArgv(t, recorded))

			assert.NotContains(t, testutil.LastCommandLine(t, copyLog), "NIX_SSHOPTS")
			assert.Equal(t, buildEnv, readPhaseTestFile(t, envPath), "copy must use the recorded global policy")
		})
	}
}

func namedBuilderTestLeaf(t *testing.T, info nixver.Info) *fleet.FleetLeaf {
	t.Helper()

	// Machine entries decoded from Nix arrive in alphabetical order. Neither
	// the first machine nor the goroutine executing the build decides who builds.
	target := testutil.NewMachine()
	target.Init("app", nil)

	builder := testutil.NewMachine()
	builder.Init("z-builder", nil)

	nixOptions := os.Getenv("NIX_SSHOPTS")
	require.NoError(t, target.InitSSH("local-test", info, nixOptions))
	require.NoError(t, builder.InitSSH("local-test", info, nixOptions))

	inst := newLocalInstallable(t)
	inst.Machines = tree.Entries[*machine.Machine]{
		{Key: "app", Value: target},
		{Key: "z-builder", Value: builder},
	}
	inst.BuildOn = "z-builder"

	return &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: target}
}

// stubCommandArgv puts a harmless command on PATH, recording each argument
// separately so argv assertions catch splitting and missing empty arguments.
func stubCommandArgv(t *testing.T, name, body string) string {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return recordPhaseTestCommand(t, dir, name, body)
}

func recordPhaseTestCommand(t *testing.T, dir, name, body string) string {
	t.Helper()

	stub := filepath.Join(dir, name)
	record := "set -e\nfor arg; do printf '%s\\0' \"$arg\"; done > \"$0.argv\"\n"
	writePhaseTestCommand(t, stub, record+body)

	return stub + ".argv"
}

func readStubArgv(t *testing.T, path string) []string {
	t.Helper()

	captured := readPhaseTestFile(t, path)
	if captured == "" {
		return []string{}
	}

	return strings.Split(strings.TrimSuffix(captured, "\x00"), "\x00")
}

func writePhaseTestCommand(t *testing.T, path, body string) {
	t.Helper()

	//nolint:gosec // the stub must be executable for the PTY transport to run it
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700))
}

func readPhaseTestFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path) //nolint:gosec // test-controlled stub output path
	require.NoError(t, err)

	return string(data)
}

func TestBuildInstallable_RejectsConflictingStore(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	builder := newRemoteMachine("10.0.0.2")
	require.NoError(t, builder.InitSSH("local-test", nixver.Info{}, ""))

	inst := newLocalInstallable(t)
	inst.BuildOn = "builder"
	inst.Machines = tree.Entries[*machine.Machine]{{Key: "builder", Value: builder}}
	inst.Nix.BuildFlags = []string{"--store", "local"}

	leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: builder}
	exc, phaseLog := testutil.NewDryRunExecutioner(t, builder, phase.Build)
	_, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "system", "")

	assert.Empty(t, testutil.CommandLines(t, phaseLog))
	require.ErrorContains(t, err, "--store")
}

func newRemoteMachine(hostname string) *machine.Machine {
	machineI := testutil.NewMachine()
	machineI.Init(hostname, nil)
	machineI.SSH.Hostname = hostname
	machineI.SSH.Port = 22
	machineI.SSH.Username = "root"

	return machineI
}

// newLocalInstallable returns an installable without a named builder, with
// the evaluated Nix command defaults.
func newLocalInstallable(t *testing.T) *installable.Installable {
	t.Helper()

	return &installable.Installable{
		Nix:      *testutil.NewNixConfig(),
		Machines: tree.Entries[*machine.Machine]{},
	}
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
	t.Setenv("NIX_SSHOPTS", "-F none")

	const (
		destination = "ssh-ng://root@192.0.2.11:22"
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
		{
			name:         "stock prefix with extra args is not stock routing",
			command:      []string{"nix", "copy", "--offline"},
			defaultFlags: []string{"--destination", "$PANIX_STORE_URL"},
		},
	}

	info := testutil.StubNixDetection(t)
	leaf := newCopyPolicyLeaf(t, info, "192.0.2.11", nil)
	exc, _ := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Build)
	built, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runCopyRouteTestCase(t, tt, leaf.Machine, built, destination)
		})
	}
}

func runCopyRouteTestCase(t *testing.T, tt copyRouteTestCase, target *machine.Machine, built installable.MetaBuild, destination string) {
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
		assert.Contains(t, line, strings.Join(tt.command, " ")+" --extra-experimental-features nix-command flakes --from "+
			built.StoreURL+" --destination "+destination)
	} else {
		assert.Contains(t, line, "/nix copy --from "+built.StoreURL+" --to "+destination+" ")
	}
}

// A configured build command must be able to satisfy the store-path contract end
// to end: the executed binary runs through the real PTY transport and its last
// output line is the closure. The argv-only tests elsewhere cannot prove that.
//
//nolint:paralleltest // The tests share a temporary eval cache and each replaces PATH.
func TestBuildInstallable_CommandOverrideEndToEnd(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	const storePath = "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub"

	for _, tt := range []struct {
		name   string
		output string
		want   string
	}{
		{"store path on the last line", "building something\n" + storePath, storePath},
		{"no store path on the last line", "built fine\ndone", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorded := stubCommandArgv(t, "build-stub", "printf '%s\\n' '"+tt.output+"'\n")
			inst := newLocalInstallable(t)
			inst.Nix.BuildCommand = []string{"build-stub", "build"}
			mach := newLocalTransferMachine(t, true)
			leaf := &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: inst, Machine: mach}
			exc, phaseLog := realExecutionerFor(t, mach)

			got, err := BuildInstallable(exc, leaf, []string{"flake#attr"}, "stub build", "")

			assert.Equal(t, []string{
				"build", "--extra-experimental-features", "nix-command flakes",
				"--no-link", "--print-out-paths", "--keep-going", "flake#attr",
			}, readStubArgv(t, recorded))

			if tt.want == "" {
				require.ErrorIs(t, err, ErrNoBuildOutputs)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Closure, "the last output line is the closure")
			assert.Empty(t, got.StoreURL, "no named store for a local build")
			assert.NotContains(t, testutil.LastCommandLine(t, phaseLog), "--store", "build_on omitted: build in the local store")
		})
	}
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
