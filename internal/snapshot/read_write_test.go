package snapshot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/filepermissions"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // isolateReadEnvironment uses t.Chdir/t.Setenv.
func TestReadReplaysLegacyExample(t *testing.T) {
	example, err := filepath.Abs(filepath.Join("..", "..", "examples", "panix-snapshot-1786805167-1786805230-manual-x7k2m9.json"))
	require.NoError(t, err)

	isolateReadEnvironment(t)

	conf, err := Read(example, nil)
	require.NoError(t, err)
	requireBuiltinTheme(t, conf, theme.DefaultName)

	assert.Equal(t, []phase.Phase{phase.Inspect, phase.Build, phase.Transfer, phase.Activate}, conf.Phases)
	require.NotNil(t, conf.Fleet)
	require.Len(t, conf.Fleet.CacheMachineInfos, 2)
	assert.Nil(t, conf.Fleet.Logs, "the older snapshot lacks the live fleet log")

	const capturedDuration = 42 * time.Second

	for leaf := range conf.Fleet.AllMachines() {
		assert.NotEmpty(t, leaf.Machine.PhaseXpaths[phase.Transfer].String())
		assert.NotEmpty(t, leaf.Installable.PhaseXpaths[phase.Build].String())
		assert.Positive(t, leaf.Machine.Logs.PhaseLogs.Len())

		if leaf.Machine.Name.String() == "workstation" {
			// Give the recording values a live fold would not produce.
			leaf.Machine.State.Update(func(state *machine.State) { state.StatusMsg = "captured status" })
			leaf.Machine.Logs.TAS.SetDuration(capturedDuration)
		}
	}

	replay, err := Read(writeSnapshot(t, t.TempDir(), conf), nil)
	require.NoError(t, err)

	rows := replay.Fleet.CacheMachineInfos
	require.Len(t, rows, 2)
	assert.Equal(t, "workstation", rows[0].MachineName.String())
	assert.Equal(t, "x86_64", rows[0].MetaInspect.Architecture.String())
	assert.Equal(t, "captured status", rows[0].State.StatusMsg.String())
	assert.Equal(t, capturedDuration, rows[0].Duration)
	assert.Equal(t, "offline-host", rows[1].MachineName.String())
	assert.Equal(t, "SSH unreachable", rows[1].State.StatusMsg.String())

	for leaf := range replay.Fleet.AllMachines() {
		if leaf.Machine.Name.String() == "workstation" {
			assertLegacyInspectCommands(t, leaf.Machine)
		}
	}
}

func assertLegacyInspectCommands(t *testing.T, m *machine.Machine) {
	t.Helper()

	log, ok := m.Logs.PhaseLogs.Get(phase.Inspect)
	require.True(t, ok)

	var descriptions []string

	log.CommandLogs.ForEach(func(_ int, cmd *command.CommandLog) bool {
		descriptions = append(descriptions, cmd.Description)
		assert.NotEmpty(t, cmd.Xpath.String())
		assert.Equal(t, cmd.Xpath.NewXpathWithAppend("label"), cmd.LabelXpath)
		assert.Equal(t, cmd.Xpath.NewXpathWithAppend("output"), cmd.OutputXpath)
		assert.Equal(t, cmd.Xpath.NewXpathWithAppend("error"), cmd.ErrorXpath)

		return true
	})
	assert.Equal(t, []string{
		"SSH reachability check", "SSH connect", "architecture", "superuser check",
		"bootstrap detection", "validate SSH config upon detected machine state",
		"system info", "kernel version", "list generations",
	}, descriptions)
}

//nolint:paralleltest // isolateReadEnvironment and nixInvocationCanary use t.Chdir/t.Setenv.
func TestReadKeepsRecordedProjectAndProfilePassive(t *testing.T) {
	workDir, _ := isolateReadEnvironment(t)
	marker := nixInvocationCanary(t)

	recorded := newSnapshotTestConfig()
	recorded.Flags.Config = writeReadFixture(t, workDir, "project.nix", `throw "recorded project was evaluated"`)
	recorded.Flags.Profile.CPU = filepath.Join(workDir, "cpu.pprof")
	path := writeSnapshot(t, t.TempDir(), recorded)

	conf, err := Read(path, nil)
	require.NoError(t, err)
	assert.Equal(t, recorded.Flags.Config, conf.Flags.Config)
	assert.Equal(t, recorded.Flags.Profile.CPU, conf.Flags.Profile.CPU)
	require.NoFileExists(t, marker, "the recorded project must not be evaluated")
	require.NoFileExists(t, recorded.Flags.Profile.CPU, "replay must not start profiling")
}

func newSnapshotTestConfig() *config.Config {
	conf := &config.Config{}
	conf.Snapshot.StartTime = time.Unix(1700000000, 0).UTC()
	conf.Snapshot.SnapshotTime = time.Unix(1700000100, 0).UTC()
	conf.Snapshot.Reason = config.SnapshotReasonManual

	return conf
}

// TestWriteCreatesMissingDir pins the contract snapshot.dir validation relies
// on (issue #30): Write creates the directory when missing.
func TestWriteCreatesMissingDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "missing", "snapshot-dir")

	conf := &config.Config{}
	conf.Snapshot.StartTime = time.Unix(1700000000, 0).UTC()
	conf.Snapshot.SnapshotTime = time.Unix(1700000100, 0).UTC()
	conf.Snapshot.Reason = config.SnapshotReasonManual

	require.NoError(t, Write(dir, conf), "Write must create a missing snapshot directory")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "Write must produce exactly one snapshot file")
	require.True(t, strings.HasPrefix(entries[0].Name(), snapshotFilePrefix))
	require.True(t, strings.HasSuffix(entries[0].Name(), ".json"))
}

// TestWriteCreatesPrivateFile pins the 0600 mode so snapshot contents do not
// become group or world readable.
func TestWriteCreatesPrivateFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, Write(dir, newSnapshotTestConfig()))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	info, err := entries[0].Info()
	require.NoError(t, err)
	assert.Equal(t, filepermissions.PrivateFilePermissions, info.Mode().Perm())
}

// TestWriteRefusesSymlink pins O_NOFOLLOW: a symlink at the snapshot name must
// fail instead of truncating the file it points at.
func TestWriteRefusesSymlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	require.NoError(t, os.WriteFile(victim, []byte("keep me"), 0o600))

	conf := newSnapshotTestConfig()
	suffix := "fixed-suffix"
	require.NoError(t, os.Symlink(victim, filepath.Join(dir, fileName(conf, suffix))))

	err := writeWithSuffix(dir, conf, suffix)
	require.Error(t, err)

	data, err := os.ReadFile(victim) //nolint:gosec // G304: test-owned t.TempDir path
	require.NoError(t, err)
	assert.Equal(t, []byte("keep me"), data, "the symlink target must not be clobbered")
}

// TestWriteRefusesPreExistingFile pins O_EXCL: a file at the snapshot name
// makes the write fail rather than overwrite it.
func TestWriteRefusesPreExistingFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	conf := newSnapshotTestConfig()
	suffix := "fixed-suffix"
	path := filepath.Join(dir, fileName(conf, suffix))

	require.NoError(t, os.WriteFile(path, []byte("keep me"), 0o644)) //nolint:gosec // intentionally loose mode under test

	err := writeWithSuffix(dir, conf, suffix)
	require.Error(t, err)

	data, err := os.ReadFile(path) //nolint:gosec // G304: test-owned t.TempDir path
	require.NoError(t, err)
	assert.Equal(t, []byte("keep me"), data, "a pre-existing snapshot must not be overwritten")

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm(), "the refused write must not change the file")
}

// TestWriteSameSecondProducesDistinctNames pins the unique suffix: snapshots
// sharing a start time, snapshot time (same second) and reason must both land
// instead of colliding at O_EXCL.
func TestWriteSameSecondProducesDistinctNames(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	conf := newSnapshotTestConfig()

	require.NoError(t, Write(dir, conf))
	require.NoError(t, Write(dir, conf))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2, "both same-second snapshots must be written")

	names := []string{entries[0].Name(), entries[1].Name()}
	assert.NotEqual(t, names[0], names[1], "snapshot names must be unique")
}
