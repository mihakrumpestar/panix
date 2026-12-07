package tui

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errHeadlessTestTransfer = errors.New("fixture transfer failed")

//nolint:paralleltest // replaces the process-wide logger
func TestHeadlessWorkflowProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		interval := 2 * time.Second
		conf := makeHeadlessProgressTestConfig(t)
		conf.Flags.Logging.ProgressInterval = new(flags.Duration(interval))

		var records bytes.Buffer

		release := make(chan struct{})

		releaseCommand := sync.OnceFunc(func() { close(release) })
		defer releaseCommand()

		writer := zerolog.SyncWriter(&records)
		previous := log.Logger
		log.Logger = zerolog.New(headlessLogWriter(func(p []byte) (int, error) {
			written, err := writer.Write(p)

			// Hold the dry-run command open without launching a process.
			if bytes.Contains(p, []byte(`"event":"command_start"`)) {
				<-release
			}

			return written, errors.Wrap(err, "capture headless log")
		}))

		t.Cleanup(func() { log.Logger = previous })

		done := make(chan error, 1)
		go func() { done <- NewHeadless(t.Context(), conf) }()

		synctest.Wait()

		output := headlessTestCommandOutput(t, conf)
		output.WriteString("older output")
		output.WriteString("starting probe")
		output.WriteString("\x1b[32mreading result\x1b[0m")
		output.WriteString("10% done")
		time.Sleep(interval)
		synctest.Wait()

		output.OverrideLastLine([]byte("75% done"))
		time.Sleep(interval + time.Second)
		synctest.Wait()

		releasedAt := time.Now()

		releaseCommand()
		require.NoError(t, <-done)
		assert.Equal(t, releasedAt, time.Now(), "completion must not wait for another tick")

		time.Sleep(interval)
		synctest.Wait()
		assertHeadlessProgressRecords(t, records.Bytes(), interval)
	})
}

//nolint:paralleltest // replaces the process-wide logger
func TestHeadlessFinalStateForCommandlessPhase(t *testing.T) {
	for _, tt := range []struct {
		name           string
		sampleProgress bool
	}{
		{name: "without_progress"},
		{name: "after_inspect_progress", sampleProgress: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Run("secrets_done", func(t *testing.T) {
				record := headlessTestCommandlessFinalRecord(t, phase.Secrets, nil, tt.sampleProgress)
				snapshot := headlessTestMachineSnapshot(t, record, "m0")
				assert.Equal(t, "info", record.Level)
				assert.Equal(t, "secrets", snapshot["phase"])
				assert.Equal(t, "done", snapshot["status"])
				assert.NotContains(t, snapshot, "error")
			})
			t.Run("transfer_failed", func(t *testing.T) {
				record := headlessTestCommandlessFinalRecord(t, phase.Transfer, errHeadlessTestTransfer, tt.sampleProgress)
				snapshot := headlessTestMachineSnapshot(t, record, "m0")
				assert.Equal(t, "error", record.Level)
				assert.Equal(t, "transfer", snapshot["phase"])
				assert.Equal(t, "failed", snapshot["status"])
				assert.Equal(t, "fixture transfer failed", snapshot["error"])
			})
		})
	}
}

//nolint:paralleltest // replaces the process-wide logger
func TestHeadlessSharedBuildProgress(t *testing.T) {
	const liveLine = "building fixture"

	for _, tt := range []struct {
		name   string
		deploy bool
	}{
		{name: "deploy", deploy: true},
		{name: "build_only"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conf := makeHeadlessProgressTestConfig(t)
			active := headlessTestFirstLeaf(t, conf)
			conf.Phases = []phase.Phase{phase.Build}

			if tt.deploy {
				conf.Phases = []phase.Phase{phase.Inspect, phase.Build, phase.Transfer}
				finishInspect := startHeadlessTestInspect(active)
				finishInspect()
			}

			build := active.Installable.Logs.PhaseLogs.GetOrCreate(phase.Build)
			build.TimeAndState.StartTimer()
			cmd := build.NewCommand(active.Installable.Xpath, "build fixture", "building", "build failed", nil, 0)
			cmd.TimeAndState.StartTimer()
			cmd.Output.WriteString(liveLine)

			record := captureHeadlessTestRecord(t, "workflow_progress", func() { logProgressState(conf) })
			first := headlessTestMachineSnapshot(t, record, "m0")
			assert.Equal(t, "build", first["phase"])
			assert.Equal(t, "running", first["status"])
			assert.Equal(t, []any{liveLine}, first["output_tail"])

			second := headlessTestMachineSnapshot(t, record, "m1")
			if tt.deploy {
				assert.Empty(t, second["phase"])
				assert.Equal(t, "pending", second["status"])
				assert.NotContains(t, second, "output_tail")
			} else {
				assert.Equal(t, "build", second["phase"])
				assert.Equal(t, "running", second["status"])
				assert.Equal(t, []any{liveLine}, second["output_tail"])
			}
		})
	}
}

//nolint:paralleltest // replaces the process-wide logger
func TestHeadlessProgressOmitsIneligibleOutput(t *testing.T) {
	for _, tt := range []struct {
		name     string
		phase    phase.Phase
		started  bool
		finished bool
	}{
		{name: "secret transfer", phase: phase.Secrets, started: true},
		{name: "pending command", phase: phase.Inspect},
		{name: "finished command", phase: phase.Inspect, started: true, finished: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conf := makeHeadlessProgressTestConfig(t)
			active := headlessTestFirstLeaf(t, conf)

			if tt.phase != phase.Inspect {
				conf.Phases = append(conf.Phases, tt.phase)

				finishInspect := startHeadlessTestInspect(active)
				finishInspect()
			}

			phaseLog := active.Machine.Logs.PhaseLogs.GetOrCreate(tt.phase)
			phaseLog.TimeAndState.StartTimer()

			cmd := phaseLog.NewCommand(active.Machine.Xpath, "fixture", "running", "failed", nil, 0)
			if tt.started {
				cmd.TimeAndState.StartTimer()
			}

			if tt.finished {
				cmd.TimeAndState.EndTimerWithError(nil)
			}

			cmd.Output.WriteString("suppressed fixture output")

			record := captureHeadlessTestRecord(t, "workflow_progress", func() { logProgressState(conf) })
			snapshot := headlessTestMachineSnapshot(t, record, "m0")
			assert.Equal(t, tt.phase.String(), snapshot["phase"])
			assert.Equal(t, "running", snapshot["status"])
			assert.NotContains(t, snapshot, "output_tail")
		})
	}
}

func headlessTestCommandlessFinalRecord(t *testing.T, finalPhase phase.Phase, phaseErr error, sampleProgress bool) headlessWorkflowRecord {
	t.Helper()

	conf := makeHeadlessProgressTestConfig(t)
	conf.Phases = []phase.Phase{phase.Inspect, finalPhase}

	active := headlessTestFirstLeaf(t, conf)
	finishInspect := startHeadlessTestInspect(active)

	if sampleProgress {
		record := captureHeadlessTestRecord(t, "workflow_progress", func() { logProgressState(conf) })
		snapshot := headlessTestMachineSnapshot(t, record, "m0")
		require.Equal(t, "inspect", snapshot["phase"])
		require.Equal(t, "running", snapshot["status"])
	}

	finishInspect()

	terminal := active.Machine.Logs.PhaseLogs.GetOrCreate(finalPhase)
	terminal.TimeAndState.StartTimer()
	terminal.TimeAndState.EndTimerWithError(phaseErr)

	return captureHeadlessTestRecord(t, "workflow_end", func() { logFinalState(conf) })
}

func headlessTestFirstLeaf(t *testing.T, conf *config.Config) *fleet.FleetLeaf {
	t.Helper()

	for leaf := range conf.Fleet.AllMachines() {
		return leaf
	}

	t.Fatal("expected a machine in the fleet")

	return nil
}

func startHeadlessTestInspect(active *fleet.FleetLeaf) func() {
	inspect := active.Machine.Logs.PhaseLogs.GetOrCreate(phase.Inspect)
	inspect.TimeAndState.StartTimer()
	cmd := inspect.NewCommand(active.Machine.Xpath, "inspect fixture", "inspecting", "inspect failed", nil, 0)
	cmd.TimeAndState.StartTimer()

	return func() {
		cmd.TimeAndState.EndTimerWithError(nil)
		inspect.TimeAndState.EndTimerWithError(nil)
	}
}

func captureHeadlessTestRecord(t *testing.T, event string, emit func()) headlessWorkflowRecord {
	t.Helper()

	var records bytes.Buffer

	previous := log.Logger
	log.Logger = zerolog.New(&records)

	defer func() { log.Logger = previous }()

	emit()

	var record headlessWorkflowRecord

	require.NoError(t, json.Unmarshal(records.Bytes(), &record))
	require.Equal(t, event, record.Event)

	return record
}

func headlessTestMachineSnapshot(t *testing.T, record headlessWorkflowRecord, name string) map[string]any {
	t.Helper()

	for _, snapshot := range record.Machines {
		if snapshot["xpath"] == name {
			return snapshot
		}
	}

	t.Fatalf("missing %s in %s: %v", name, record.Event, record.Machines)

	return nil
}

type headlessLogWriter func([]byte) (int, error)

func (write headlessLogWriter) Write(p []byte) (int, error) {
	return write(p)
}

func headlessTestCommandOutput(t *testing.T, conf *config.Config) *buffer.LinesBufVer {
	t.Helper()

	for leaf := range conf.Fleet.AllMachines() {
		phaseLog, ok := leaf.Machine.Logs.PhaseLogs.Get(phase.Inspect)
		if !ok {
			continue
		}

		cmd, ok := phaseLog.CommandLogs.Last()
		require.True(t, ok)

		return cmd.Output
	}

	t.Fatal("expected a running inspect command")

	return nil
}

func makeHeadlessProgressTestConfig(t *testing.T) *config.Config {
	t.Helper()

	conf := makeTestConfig()
	conf.Phases = []phase.Phase{phase.Inspect}
	conf.Flags.DryRun = true
	conf.Flags.RequireAllSuccess = true
	conf.Flags.Runtime.MaxConcurrency = 1

	var first *fleet.FleetLeaf
	for first = range conf.Fleet.AllMachines() {
		break
	}

	require.NotNil(t, first)
	first.Machine.Xpath = xpath.New("m0")

	second := &machine.Machine{}
	second.Init("m1", &first.Installable.Attributes)
	first.Installable.Machines = append(first.Installable.Machines, tree.Entry[*machine.Machine]{Key: "m1", Value: second})

	for leaf := range conf.Fleet.AllMachines() {
		leaf.Machine.SSH.Hostname = "localhost"
		require.NoError(t, leaf.Machine.SSH.Init("localhost", "localhost", nixver.Info{}, ""))
	}

	return conf
}

type headlessWorkflowRecord struct {
	Event    string           `json:"event"`
	Level    string           `json:"level"`
	Machines []map[string]any `json:"machines"`
}

func assertHeadlessProgressRecords(t *testing.T, data []byte, interval time.Duration) {
	t.Helper()

	var events []string

	var elapsed float64

	for line := range bytes.SplitSeq(bytes.TrimSpace(data), []byte("\n")) {
		var record headlessWorkflowRecord

		require.NoError(t, json.Unmarshal(line, &record))

		if !strings.HasPrefix(record.Event, "workflow_") {
			continue
		}

		events = append(events, record.Event)
		if record.Event != "workflow_progress" {
			for _, mach := range record.Machines {
				assert.NotContains(t, mach, "output_tail")
			}

			continue
		}

		elapsed += interval.Seconds()

		assert.Equal(t, "info", record.Level)
		require.Len(t, record.Machines, 2)
		assert.Equal(t, "m0", record.Machines[0]["xpath"])
		assert.Equal(t, "m1", record.Machines[1]["xpath"])

		running, pending := record.Machines[0], record.Machines[1]
		if running["status"] == "pending" {
			running, pending = pending, running
		}

		latest := "10% done"
		if elapsed > interval.Seconds() {
			latest = "75% done"
		}

		assert.Equal(t, map[string]any{
			"xpath": running["xpath"], "status": "running", "phase": "inspect",
			"duration": elapsed, "status_msg": "detecting architecture",
			"output_tail": []any{"starting probe", "reading result", latest},
		}, running)
		assert.Equal(t, map[string]any{
			"xpath": pending["xpath"], "status": "pending", "phase": "", "duration": float64(0),
		}, pending)
	}

	assert.Equal(t, []string{"workflow_start", "workflow_progress", "workflow_progress", "workflow_end"}, events)
}
