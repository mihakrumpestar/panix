package tui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/logger"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/workflow"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

var errMachinesFailed = errors.New("one or more machines failed")

const (
	progressTailLines     = 3
	progressTailLineBytes = 512
)

func NewHeadless(ctx context.Context, conf *config.Config) error {
	workflowI, err := workflow.NewWorkflow(ctx, conf)
	if err != nil {
		return errors.Wrap(err, "failed to create workflow")
	}

	log.Info().
		Str("event", "workflow_start").
		Int("machine_count", workflowI.MachineCount()).
		Msg("workflow started")

	var progress sync.WaitGroup

	if interval := conf.Flags.Logging.ProgressInterval; interval != nil && *interval > 0 {
		progress.Go(func() {
			logWorkflowProgress(ctx, conf, workflowI.Done(), interval.Duration())
		})
	}

	err = workflowI.StartWorkflow()

	// The progress logger and final summary share the fleet recalculation caches.
	progress.Wait()
	logFinalState(conf)

	if err != nil {
		return errors.Wrap(err, "workflow execution failed")
	}

	return nil
}

func logWorkflowProgress(ctx context.Context, conf *config.Config, workflowDone <-chan struct{}, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-workflowDone:
			return
		case <-ticker.C:
		}

		// A tick can be ready at the same time as cancellation or completion.
		select {
		case <-ctx.Done():
			return
		case <-workflowDone:
			return
		default:
			logProgressState(conf)
		}
	}
}

type machineProgress struct {
	Xpath      xpath.Xpath `json:"xpath"`
	Status     string      `json:"status"`
	Phase      string      `json:"phase"`
	Duration   Duration    `json:"duration"`
	StatusMsg  string      `json:"status_msg,omitempty"`
	OutputTail []string    `json:"output_tail,omitempty"`
}

func logProgressState(conf *config.Config) {
	conf.Fleet.Recalculate(conf.Phases)

	rows := conf.Fleet.CacheMachineInfos
	states := make([]machineProgress, 0, len(rows))
	// Machines using the same build get the same snapshot of its output.
	tails := make(map[*command.CommandLog][]string)

	for i := range rows {
		row := &rows[i]
		state := &row.State

		status := string(state.Status)
		if status == "" {
			status = "pending"
		}

		entry := machineProgress{
			Xpath:     row.Xpath,
			Status:    status,
			Phase:     string(state.Phase),
			Duration:  Duration(row.Duration),
			StatusMsg: state.StatusMsg.String(),
		}

		// Keep secret transfers status-only.
		if cmd := row.LastCommand; state.Status == stats.Running && state.Phase != phase.Secrets && progressCommandRunning(cmd) {
			tail, ok := tails[cmd]
			if !ok {
				tail = progressOutputTail(cmd)
				tails[cmd] = tail
			}

			entry.OutputTail = tail
		}

		states = append(states, entry)
	}

	log.Info().
		Str("event", "workflow_progress").
		Interface("machines", states).
		Msg("workflow progress")
}

func progressCommandRunning(cmd *command.CommandLog) bool {
	if cmd == nil {
		return false
	}

	timing := cmd.TimeAndState.Load()

	return timing.HasStarted() && !timing.IsFinished()
}

func progressOutputTail(cmd *command.CommandLog) []string {
	var tail []string

	for _, line := range cmd.Output.Tail(progressTailLines, progressTailLineBytes) {
		// The byte cap can cut through a rune or escape sequence.
		clean := style.StripANSI(style.SanitizeTerminalOutput(nil, line))
		if text := strings.TrimSpace(string(clean)); text != "" {
			tail = append(tail, text)
		}
	}

	return tail
}

// Duration that outputs as float64 in seconds.
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).Seconds()) //nolint:wrapcheck
}

type MachineState struct {
	Xpath    xpath.Xpath `json:"xpath"`
	Status   string      `json:"status"`
	Phase    string      `json:"phase"`
	Duration Duration    `json:"duration"`
	Error    string      `json:"error,omitempty"`
}

func logFinalState(conf *config.Config) {
	conf.Fleet.Recalculate(conf.Phases) // Needed, since this is generally only done in TUI

	anyFailed := false
	rows := conf.Fleet.CacheMachineInfos
	states := make([]MachineState, 0, len(rows))

	for i := range rows {
		row := &rows[i]
		machineState := &row.State

		entry := MachineState{
			Xpath:    row.Xpath,
			Status:   string(machineState.Status),
			Phase:    string(machineState.Phase),
			Duration: Duration(row.Duration),
		}

		if machineState.Status == stats.Failed {
			anyFailed = true

			if machineState.Error != nil {
				entry.Error = machineState.Error.Error()
			}
		}

		states = append(states, entry)
	}

	var workflowErr error
	if anyFailed {
		workflowErr = errMachinesFailed
	}

	sublog := log.With().Str("event", "workflow_end").Logger()

	logger.ResultEvent(sublog, "workflow completed", workflowErr, func(event *zerolog.Event) {
		event.Interface("machines", states)
	})
}
