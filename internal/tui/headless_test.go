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

//nolint:paralleltest // replaces the process-wide logger
func TestHeadlessWorkflowProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		interval := 2 * time.Second
		conf := makeHeadlessProgressTestConfig(t)
		conf.Flags.Logging.ProgressInterval = &interval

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

type headlessLogWriter func([]byte) (int, error)

func (write headlessLogWriter) Write(p []byte) (int, error) {
	return write(p)
}

func headlessTestCommandOutput(t *testing.T, conf *config.Config) *buffer.LinesBufVer {
	t.Helper()

	for _, leaf := range conf.Fleet.AllMachines() {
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
	for _, first = range conf.Fleet.AllMachines() {
		break
	}

	require.NotNil(t, first)
	first.Machine.Xpath = xpath.New("m0")

	second := &machine.Machine{}
	require.NoError(t, second.Init("m1", &first.Installable.Attributes))
	first.Installable.Machines.Set("m1", second)

	for _, leaf := range conf.Fleet.AllMachines() {
		leaf.Machine.SSH.Hostname = "localhost"
		require.NoError(t, leaf.Machine.SSH.Init("localhost", "localhost", nixver.Info{}))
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
