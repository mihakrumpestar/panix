package snapshot

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/filepermissions"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/jsonerror"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // isolateReadEnvironment and nixInvocationCanary use t.Chdir/t.Setenv.
func TestReadRejectsInvalidFleetBeforeResolvingThemes(t *testing.T) {
	workDir, _ := isolateReadEnvironment(t)
	marker := nixInvocationCanary(t)

	path := writeReadFixture(t, workDir, "invalid.json", `{"flags":{"tui":{"theme":"custom"}},"fleet":[]}`)
	themesFile := writeReadFixture(t, workDir, "theme.nix", "{ themes.custom = {}; }")
	conf, err := Read(path, &themesFile)
	require.ErrorContains(t, err, "failed to decode snapshot")
	assert.Nil(t, conf)
	require.NoFileExists(t, marker, "an invalid snapshot must not resolve themes")
}

func TestReadReplaysFixture(t *testing.T) {
	t.Parallel()

	themesFile := filepath.Join(t.TempDir(), "missing-themes.nix")
	conf, err := Read(filepath.Join("testdata", "replay.json"), &themesFile)
	require.NoError(t, err)

	assertReplayMachineRows(t, conf)

	replay, err := Read(writeSnapshot(t, t.TempDir(), conf), &themesFile)
	require.NoError(t, err)
	requireBuiltinTheme(t, replay, theme.DefaultName)

	assert.Equal(t, "fixture", replay.Snapshot.PanixVersion)
	assert.Equal(t, "2024-01-01T00:00:00Z", replay.Snapshot.StartTime.Format(time.RFC3339))
	assert.Equal(t, "2024-01-01T00:00:08Z", replay.Snapshot.SnapshotTime.Format(time.RFC3339))
	require.NotNil(t, replay.Snapshot.WorkflowError)
	assert.Equal(t, "recorded probe failure", replay.Snapshot.WorkflowError.Error())

	_, exists := replay.OutputTypes.Get("exampleOutputs")
	assert.True(t, exists)
	assert.Equal(t, []phase.Phase{phase.Inspect, phase.Build}, replay.Phases)
	require.NotNil(t, replay.Fleet)
	assert.Nil(t, replay.Fleet.Logs, "the recording lacks the live fleet log")
	assertReplayMachineRows(t, replay)

	for leaf := range replay.Fleet.AllMachines() {
		assert.NotEmpty(t, leaf.Machine.PhaseXpaths[phase.Transfer].String())
		assert.NotEmpty(t, leaf.Installable.PhaseXpaths[phase.Build].String())

		if leaf.Machine.Name.String() != "sample-node" {
			continue
		}

		require.NotNil(t, leaf.Installable.MetaBuild)
		assert.Equal(t, "fixture-output", leaf.Installable.MetaBuild.Closure)
		requireReplayCommand(t, leaf.Installable.Logs, phase.Build, "demo/nixosConfigurations/demo-system/build/0/assemble")
		cmd := requireReplayCommand(t, leaf.Machine.Logs, phase.Inspect, "demo/nixosConfigurations/demo-system/sample-node/inspect/0/probe")
		assert.Equal(t, "probe", cmd.Description)
		require.NotNil(t, cmd.TimeAndState)
		duration, durationErr := cmd.TimeAndState.Load().Duration()
		require.NoError(t, durationErr)
		assert.Equal(t, time.Second, duration)
	}
}

func assertReplayMachineRows(t *testing.T, replay *config.Config) {
	t.Helper()

	const capturedDuration = 42 * time.Second // Unlike the wall-clock delta in the fixture, which is 7s.

	rows := replay.Fleet.CacheMachineInfos
	require.Len(t, rows, 2)

	offline, sample := rows[0], rows[1]
	assert.Equal(t, "offline-node", offline.MachineName.String(), "names determine row order, not JSON member order")
	assert.Equal(t, stats.Failed, offline.State.Status)
	assert.Equal(t, "recorded unreachable", offline.State.StatusMsg.String())
	assert.Equal(t, "sample-node", sample.MachineName.String())
	assert.Equal(t, "aarch64", sample.MetaInspect.Architecture.String())
	assert.True(t, sample.MetaInspect.SSHConnectable)
	assert.True(t, sample.MetaInspect.IsRoot)
	assert.Equal(t, stats.Done, sample.State.Status)
	assert.Equal(t, machine.SSHTypeRegular, sample.State.ActiveSSH)
	assert.Equal(t, "recorded ready", sample.State.StatusMsg.String())
	assert.Equal(t, capturedDuration, sample.Duration)
}

func TestReadKeepsRecordedIdentities(t *testing.T) {
	t.Parallel()

	const fixture = `{"fleet":{"flakes":{"flake-key":{
		"name":"saved flake","xpath":"archive/root",
		"installables":{"group-key":{"output-key":{
			"name":"saved output","type":"saved type","xpath":"archive/output",
			"preset":{"buildPath":"saved.path"},
			"machines":{
				"host-key":{"name":"saved host","xpath":"archive/host"},
				"other-key":{"name":"other host"}
			}
		}}}
	}}}}`

	path := writeReadFixture(t, t.TempDir(), "identities.json", fixture)
	conf, err := Read(path, nil)
	require.NoError(t, err)

	rows := conf.Fleet.CacheMachineInfos
	require.Len(t, rows, 2)
	assert.Equal(t, "saved flake", rows[0].FlakeName.String())
	assert.Equal(t, "saved type", rows[0].OutputType.String())
	assert.Equal(t, "saved output", rows[0].OutputName.String())
	assert.Equal(t, "saved host", rows[0].MachineName.String())
	assert.Equal(t, "archive/host", rows[0].Xpath.String())
	assert.Equal(t, "other host", rows[1].MachineName.String())
	assert.Equal(t, "archive/output/other-key", rows[1].Xpath.String())

	for leaf := range conf.Fleet.AllMachines() {
		assert.Equal(t, "saved.path", leaf.Installable.Preset.BuildPath)
		assert.Equal(t, "archive/root/inspect", leaf.Flake.PhaseXpaths[phase.Inspect].String())
		assert.Equal(t, "archive/output/build", leaf.Installable.PhaseXpaths[phase.Build].String())
		assert.Equal(t, leaf.Machine.Xpath.String()+"/inspect", leaf.Machine.PhaseXpaths[phase.Inspect].String())
	}
}

func requireReplayCommand(t *testing.T, recordedLogs *logs.Logs, logPhase phase.Phase, xpath string) *command.CommandLog {
	t.Helper()

	require.NotNil(t, recordedLogs)
	log, ok := recordedLogs.PhaseLogs.Get(logPhase)
	require.True(t, ok)
	require.NotNil(t, log)

	cmd, ok := log.CommandLogs.Get(0)
	require.True(t, ok)
	require.NotNil(t, cmd)
	assert.Equal(t, xpath, cmd.Xpath.String())
	assert.Equal(t, xpath+"/label", cmd.LabelXpath.String())
	assert.Equal(t, xpath+"/output", cmd.OutputXpath.String())
	assert.Equal(t, xpath+"/error", cmd.ErrorXpath.String())

	return cmd
}

func TestReadRestoresFleetAndFlakeCommandXpaths(t *testing.T) {
	t.Parallel()

	const fixture = `{
  "extraMetadata": true,
  "fleet": {
    "logs": {"phaseLogs": [
      {"key": "inspect", "value": {"commandLogs": [{"xpath": "inspect/0/check", "output": ["fleet"], "extraField": 1}, null]}}
    ]},
    "flakes": {
      "example": {
        "xpath": "example",
        "logs": {"phaseLogs": [
          {"key": "build", "value": {"commandLogs": [{"xpath": "example/build/0/check", "output": ["flake"]}]}},
          {"key": "inspect", "value": null},
          {"key": "activate", "value": {"commandLogs": null}}
        ]},
        "installables": {"nixosConfigurations": {"workstation": {"extraField": 1}}}
      },
      "legacy": {"logs": null}
    }
  }
}`

	path := writeReadFixture(t, t.TempDir(), "scoped-logs.json", fixture)
	conf, err := Read(path, nil)
	require.NoError(t, err)
	require.Equal(t, 2, conf.Fleet.Flakes.Len())

	exampleFlake, ok := conf.Fleet.Flakes.Get("example")
	require.True(t, ok)
	configurations, ok := exampleFlake.Installables.Get("nixosConfigurations")
	require.True(t, ok)
	workstation, ok := configurations.Get("workstation")
	require.True(t, ok)
	assert.Nil(t, workstation.Logs, "the installable lacks recorded logs")

	legacy, ok := conf.Fleet.Flakes.Get("legacy")
	require.True(t, ok)
	assert.Nil(t, legacy.Logs, "the flake lacks recorded logs")

	for _, scope := range []struct {
		logs  *logs.Logs
		phase phase.Phase
		xpath string
	}{
		{conf.Fleet.Logs, phase.Inspect, "inspect/0/check"},
		{exampleFlake.Logs, phase.Build, "example/build/0/check"},
	} {
		requireReplayCommand(t, scope.logs, scope.phase, scope.xpath)
	}
}

func TestSnapshotRoundTripKeepsPhaseLogOrderAtEveryScope(t *testing.T) {
	t.Parallel()

	const records = `{"phaseLogs":[
		{"key":"transfer","value":null},
		{"key":"inspect","value":null},
		{"key":"activate","value":null},
		{"key":"future","value":null}
	]}`

	const fixture = `{
		"phases": ["inspect", "transfer"],
		"fleet": {
			"logs": %s,
			"flakes": {"example": {"logs": %s, "installables": {
				"packages": {"app": {"logs": %s, "machines": {"host": {"logs": %s}}}}
			}}}
		}
	}`

	path := writeReadFixture(t, t.TempDir(), "order.json", fmt.Sprintf(fixture, records, records, records, records))
	conf, err := Read(path, nil)
	require.NoError(t, err)

	replay, err := Read(writeSnapshot(t, t.TempDir(), conf), nil)
	require.NoError(t, err)
	assert.Equal(t, []phase.Phase{phase.Inspect, phase.Transfer}, replay.Phases)

	flk, ok := replay.Fleet.Flakes.Get("example")
	require.True(t, ok)
	packages, ok := flk.Installables.Get("packages")
	require.True(t, ok)
	output, ok := packages.Get("app")
	require.True(t, ok)
	host, ok := output.Machines.Get("host")
	require.True(t, ok)

	for _, scope := range []*logs.Logs{replay.Fleet.Logs, flk.Logs, output.Logs, host.Logs} {
		require.NotNil(t, scope)

		var actual []phase.Phase

		for p, log := range scope.PhaseLogs.All {
			assert.Nil(t, log, "null log for %s must stay null", p)

			actual = append(actual, p)
		}

		assert.Equal(t, []phase.Phase{phase.Transfer, phase.Inspect, phase.Activate, "future"}, actual)
	}
}

func TestSnapshotRoundTripKeepsCommandLists(t *testing.T) {
	t.Parallel()

	const fixture = `{"fleet":{"logs":{"phaseLogs":[
		{"key":"build","value":{"commandLogs":[]}},
		{"key":"inspect","value":{"commandLogs":null}},
		{"key":"transfer","value":{}},
		{"key":"activate","value":{"commandLogs":[null,{"description":"switch"},null]}}
	]}}}`

	path := writeReadFixture(t, t.TempDir(), "commands.json", fixture)
	conf, err := Read(path, nil)
	require.NoError(t, err)

	replay, err := Read(writeSnapshot(t, t.TempDir(), conf), nil)
	require.NoError(t, err)

	records := replay.Fleet.Logs.PhaseLogs.Records()
	for _, key := range []phase.Phase{phase.Build, phase.Inspect, phase.Transfer, phase.Activate} {
		require.NotNil(t, records[key], "missing %s log", key)
	}

	assert.NotNil(t, records[phase.Build].CommandLogs, "an explicit empty array must not become null")
	assert.Zero(t, records[phase.Build].CommandLogs.Length())
	assert.Nil(t, records[phase.Inspect].CommandLogs, "null must not become an empty array")
	assert.Nil(t, records[phase.Transfer].CommandLogs, "an absent list must not become an empty array")

	commands := records[phase.Activate].CommandLogs
	require.Equal(t, 3, commands.Length())
	first, _ := commands.Get(0)
	middle, _ := commands.Get(1)
	last, _ := commands.Get(2)

	assert.Nil(t, first)
	require.NotNil(t, middle)
	assert.Equal(t, "switch", middle.Description)
	assert.Nil(t, last)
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

func TestWriteMatchesConfigJSON(t *testing.T) {
	t.Parallel()

	conf := newSnapshotTestConfig()
	path := writeSnapshot(t, t.TempDir(), conf)
	data, err := os.ReadFile(path) //nolint:gosec // path is the test-produced snapshot
	require.NoError(t, err)

	configJSON, err := json.Marshal(conf, json.FormatNilMapAsNull(true), json.FormatNilSliceAsNull(true))
	require.NoError(t, err)
	assert.JSONEq(t, string(configJSON), string(data))
}

func TestSnapshotRoundTripWithNonUTF8CommandError(t *testing.T) {
	t.Parallel()

	conf := newSnapshotTestConfig()
	conf.Snapshot.WorkflowError = jsonerror.New(errors.New("probe failed: a\xffb"))

	replay, err := Read(writeSnapshot(t, t.TempDir(), conf), nil)
	require.NoError(t, err)
	require.EqualError(t, replay.Snapshot.WorkflowError, "probe failed: a\ufffdb")
	require.EqualError(t, conf.Snapshot.WorkflowError, "probe failed: a\xffb")
}

// TestWriteCreatesMissingDir pins the contract snapshot.dir validation relies
// on (issue #30): Write creates the directory when missing.
func TestWriteCreatesMissingDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "missing", "snapshot-dir")

	require.NoError(t, Write(dir, newSnapshotTestConfig()), "Write must create a missing snapshot directory")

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

	path := writeSnapshot(t, t.TempDir(), newSnapshotTestConfig())
	info, err := os.Lstat(path)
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
