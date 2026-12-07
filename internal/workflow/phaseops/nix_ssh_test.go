package phaseops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const recordedBuildClosure = "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-stub"

func stubDetectedNix(t *testing.T, body string) (string, nixver.Info) {
	t.Helper()

	recorded := stubCommandArgv(t, "nix", "if [ \"$1\" = --version ]; then printf '%s\\n' 'nix (Nix) 2.34.0'; exit; fi\n"+body)
	info, err := nixver.Detect()
	require.NoError(t, err)
	require.Equal(t, []string{"--version"}, readStubArgv(t, recorded))
	require.NoError(t, os.Remove(recorded))

	return recorded, *info
}

func recordedNixBuildBody() string {
	return "if [ \"$1\" = build ]; then printf '%s\\n' " + recordedBuildClosure + "; fi\n"
}

type sameURLCopyCase struct {
	name      string
	configure func(*machine.Machine, *installable.Installable)
	wantError string
}

//nolint:paralleltest // These recorder fixtures change process-wide PATH and SSH options.
func TestStockCopyChecksSameURLTransport(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	for _, tt := range []sameURLCopyCase{
		{name: "same URL still copies"},
		{
			name: "same URL with unrelated build environment",
			configure: func(_ *machine.Machine, out *installable.Installable) {
				out.Nix.BuildEnv = map[string]string{"NIX_BUILD_CORES": "4"}
			},
		},
		{
			name: "same URL but different jump and trust flags",
			configure: func(target *machine.Machine, _ *installable.Installable) {
				target.SSH.ExtraFlags = []string{"-J", "redacted-jump.test"}
				target.SSH.DisableStrictKeyChecking = true
			},
			wantError: "different global SSH options",
		},
		{
			name: "same URL but different flag precedence",
			configure: func(_ *machine.Machine, out *installable.Installable) {
				out.Nix.BuildEnv = map[string]string{"NIX_SSHOPTS": "-o ConnectTimeout=3 -o ConnectTimeout=7"}
				out.Nix.CopyEnv = map[string]string{"NIX_SSHOPTS": "-o ConnectTimeout=7 -o ConnectTimeout=3"}
			},
			wantError: "different global SSH options",
		},
		{
			name: "same URL but different SSH config",
			configure: func(target *machine.Machine, _ *installable.Installable) {
				target.SSH.ExtraFlags = []string{"-F", "/redacted-config"}
			},
			wantError: "different SSH config files",
		},
		{
			name: "same URL but different agent",
			configure: func(_ *machine.Machine, out *installable.Installable) {
				out.Nix.CopyEnv = map[string]string{"SSH_AUTH_SOCK": "/redacted-agent"}
			},
			wantError: "different transport environment",
		},
		{
			name: "same URL but different HOME",
			configure: func(_ *machine.Machine, out *installable.Installable) {
				out.Nix.CopyEnv = map[string]string{"HOME": "/redacted-home"}
			},
			wantError: "different transport environment",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkSameURLCopy(t, tt)
		})
	}
}

func checkSameURLCopy(t *testing.T, tt sameURLCopyCase) {
	t.Helper()

	recorded, info := stubDetectedNix(t, recordedNixBuildBody())
	leaf := newCopyPolicyLeaf(t, info, "192.0.2.10", tt.configure)
	buildExec, _ := realExecutionerFor(t, leaf.Machine)
	built, err := BuildInstallable(buildExec, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)
	require.NoError(t, os.Remove(recorded))
	assert.Equal(t, leaf.Machine.SSH.NixStoreURL(), built.StoreURL)
	assert.False(t, CanSkipClosureCopy(leaf, built, false))

	copyExec, copyLog := realExecutionerFor(t, leaf.Machine)

	err = CopyClosure(copyExec, leaf, built, false)
	if tt.wantError != "" {
		require.ErrorContains(t, err, tt.wantError)
		assert.NotContains(t, err.Error(), "redacted-")
		assert.Empty(t, testutil.CommandLines(t, copyLog))
		assert.NoFileExists(t, recorded)

		return
	}

	require.NoError(t, err)
	assert.Equal(t, []string{
		"copy", "--from", built.StoreURL, "--to", built.StoreURL,
		"--extra-experimental-features", "nix-command flakes", "--no-check-sigs", recordedBuildClosure,
	}, readStubArgv(t, recorded))
}

func newCopyPolicyLeaf(t *testing.T, info nixver.Info, targetHost string,
	configure func(*machine.Machine, *installable.Installable),
) *fleet.FleetLeaf {
	t.Helper()

	builder := newRemoteMachine("192.0.2.10")
	target := newRemoteMachine(targetHost)
	out := newLocalInstallable(t)
	out.BuildOn = "builder"

	out.Machines = tree.Entries[*machine.Machine]{
		{Key: "builder", Value: builder},
		{Key: "target", Value: target},
	}
	if configure != nil {
		configure(target, out)
	}

	for _, mach := range []*machine.Machine{builder, target} {
		require.NoError(t, mach.InitSSH("local-test", info, os.Getenv("NIX_SSHOPTS")))
	}

	return &fleet.FleetLeaf{Flake: &flake.Flake{}, Installable: out, Machine: target}
}

func TestStockRemoteNixUsesStartupExecutableDespitePhasePath(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("NIX_SSHOPTS", "-F none")

	const envBody = `printf '%s\n' "$PATH" "$HOME" "$SSH_AUTH_SOCK" "$XDG_CACHE_HOME" > "$0.env"` + "\n"

	recorded, info := stubDetectedNix(t, envBody+recordedNixBuildBody())
	pinned, err := filepath.EvalSymlinks(strings.TrimSuffix(recorded, ".argv"))
	require.NoError(t, err)
	buildPath, copyPath := t.TempDir(), t.TempDir()
	buildShadow := recordPhaseTestCommand(t, buildPath, "nix", "")
	copyShadow := recordPhaseTestCommand(t, copyPath, "nix", "")

	leaf := newCopyPolicyLeaf(t, info, "192.0.2.11", nil)
	out := leaf.Installable
	out.Nix.BuildEnv = map[string]string{"PATH": buildPath, "HOME": "/mock-home", "SSH_AUTH_SOCK": "/mock-agent"}
	out.Nix.CopyEnv = map[string]string{"PATH": copyPath, "HOME": "/mock-home", "SSH_AUTH_SOCK": "/mock-agent"}

	buildExec, buildLog := realExecutionerFor(t, leaf.Machine)
	built, err := BuildInstallable(buildExec, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err)
	assert.Contains(t, testutil.LastCommandLine(t, buildLog), pinned+" build ")
	assert.NotContains(t, testutil.LastCommandLine(t, buildLog), "/mock-agent")
	assert.Equal(t, buildPath+"\n/mock-home\n/mock-agent\n"+filepath.Join(cache, "panix")+"\n", readPhaseTestFile(t, pinned+".env"))
	assert.NoFileExists(t, buildShadow)

	copyExec, copyLog := realExecutionerFor(t, leaf.Machine)
	require.NoError(t, CopyClosure(copyExec, leaf, built, false))
	assert.Contains(t, testutil.LastCommandLine(t, copyLog), pinned+" copy ")
	assert.NotContains(t, testutil.LastCommandLine(t, copyLog), "/mock-home")
	assert.Equal(t, copyPath+"\n/mock-home\n/mock-agent\n"+cache+"\n", readPhaseTestFile(t, pinned+".env"))
	assert.NoFileExists(t, copyShadow)
}

func TestRemoteBuildWrapperCanUseStockOrCustomCopy(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NIX_SSHOPTS", "-F none")

	const (
		sshEnvBody = `printf '%s' "$NIX_SSHOPTS" > "$0.env"` + "\n"
		sshOptions = "-F none -o StrictHostKeyChecking=accept-new"
	)

	nixRecord, info := stubDetectedNix(t, sshEnvBody)
	wrapperPath := t.TempDir()
	buildRecord := recordPhaseTestCommand(t, wrapperPath, "build-wrapper", sshEnvBody+recordedNixBuildBody())
	copyRecord := recordPhaseTestCommand(t, wrapperPath, "custom-copy", "")
	shadowNix := recordPhaseTestCommand(t, wrapperPath, "nix", "")
	leaf := newCopyPolicyLeaf(t, info, "192.0.2.10", nil)
	out := leaf.Installable
	out.Nix.BuildCommand = []string{"build-wrapper", "build"}
	out.Nix.BuildEnv = map[string]string{"PATH": wrapperPath}
	out.Nix.CopyEnv = map[string]string{"PATH": wrapperPath}

	buildExec, _ := realExecutionerFor(t, leaf.Machine)
	built, err := BuildInstallable(buildExec, leaf, []string{"flake#attr"}, "system", "")
	require.NoError(t, err, "a build-only invocation does not require a custom copy")
	assert.Contains(t, readStubArgv(t, buildRecord), built.StoreURL)
	assert.Equal(t, leaf.Machine.SSH.NixStoreURL(), built.StoreURL)

	copyExec, _ := realExecutionerFor(t, leaf.Machine)
	require.NoError(t, CopyClosure(copyExec, leaf, built, false))
	assert.Equal(t, []string{
		"copy", "--from", built.StoreURL, "--to", built.StoreURL,
		"--extra-experimental-features", "nix-command flakes", "--no-check-sigs", recordedBuildClosure,
	}, readStubArgv(t, nixRecord))
	assert.Equal(t, sshOptions, readPhaseTestFile(t, strings.TrimSuffix(buildRecord, ".argv")+".env"))
	assert.Equal(t, sshOptions, readPhaseTestFile(t, strings.TrimSuffix(nixRecord, ".argv")+".env"))
	assert.NoFileExists(t, shadowNix)

	require.NoError(t, os.Remove(nixRecord))

	out.Nix.CopyEnv["NIX_SSHOPTS"] = "-o ConnectTimeout=3"
	copyExec, copyLog := realExecutionerFor(t, leaf.Machine)
	require.ErrorContains(t, CopyClosure(copyExec, leaf, built, false), "different global SSH options")
	assert.Empty(t, testutil.CommandLines(t, copyLog))
	assert.NoFileExists(t, nixRecord)

	out.Nix.CopyCommand = []string{"custom-copy", "copy"}

	assert.False(t, CanSkipClosureCopy(leaf, built, false))
	require.NoError(t, CopyClosure(copyExec, leaf, built, false))
	assert.Equal(t, []string{
		"copy", "--extra-experimental-features", "nix-command flakes",
		"--from", built.StoreURL, "--to", built.StoreURL, "--no-check-sigs", recordedBuildClosure,
	}, readStubArgv(t, copyRecord))
}

func TestLocalCustomCopySkipsWithoutLaunching(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	recorded := recordPhaseTestCommand(t, dir, "custom-copy", "")
	out := newLocalInstallable(t)
	out.Nix.CopyCommand = []string{"custom-copy"}
	out.Nix.CopyDefaultFlags = []string{"--destination", "$PANIX_STORE_URL"}
	out.Nix.CopyEnv = map[string]string{"PATH": dir}
	leaf := &fleet.FleetLeaf{Installable: out, Machine: newLocalTransferMachine(t, true)}
	built := installable.MetaBuild{Closure: recordedBuildClosure}
	exc, phaseLog := realExecutionerFor(t, leaf.Machine)

	assert.True(t, CanSkipClosureCopy(leaf, built, false))
	require.NoError(t, CopyClosure(exc, leaf, built, false))
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
	assert.NoFileExists(t, recorded)
}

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

	recorded, info := stubDetectedNix(t, `printf '%s' "$NIX_SSHOPTS" > "$0.env"`+"\n")
	target := newRemoteMachine("192.0.2.10")
	require.NoError(t, target.InitSSH("local-test", info, nixOptions))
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

func TestCopyClosureRejectsUnrecordedSSHPolicyAndPhaseConfigChanges(t *testing.T) {
	t.Setenv("NIX_SSHOPTS", "")

	leaf := newCopyPolicyLeaf(t, nixver.Info{}, "192.0.2.10", nil)
	dest := leaf.Machine.GetActiveSSH().NixStoreURL()
	built := installable.MetaBuild{
		Closure:  recordedBuildClosure,
		StoreURL: dest, // An equal URL is not provenance.
	}
	assert.False(t, CanSkipClosureCopy(leaf, built, false))

	exc, phaseLog := testutil.NewDryRunExecutioner(t, leaf.Machine, phase.Transfer)
	require.ErrorContains(t, CopyClosure(exc, leaf, built, false), "no recorded SSH policy")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))

	built = installable.MetaBuild{Closure: built.Closure}
	leaf.Installable.BuildOn = ""
	leaf.Installable.Nix.CopyEnv = map[string]string{"NIX_SSHOPTS": "-F /other/config"}
	require.ErrorContains(t, CopyClosure(exc, leaf, built, false), "different SSH config file")
	assert.Empty(t, testutil.CommandLines(t, phaseLog))
}
