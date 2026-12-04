package phaselogs

import (
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

type PhaseLog struct {
	CommandLogs  *commandList                           `json:"command_logs"`
	TimeAndState *atomictimeandstate.AtomicTimeAndState `json:"time_and_state"`
}

func NewPhaseLog() *PhaseLog {
	return &PhaseLog{
		CommandLogs:  &commandList{entries: []*command.CommandLog{}},
		TimeAndState: atomictimeandstate.New(),
	}
}

func (pLog *PhaseLog) NewCommand(
	phaseXpath xpath.Xpath,
	description, statusIfRunning, statusIfFailed string,
	commandToRun []string,
	maxOutputLines uint64,
) *command.CommandLog {
	cmds := pLog.CommandLogs
	cmds.mu.Lock()
	defer cmds.mu.Unlock()

	commandLog := command.NewCommandLog(
		phaseXpath,
		len(cmds.entries),
		description,
		statusIfRunning,
		statusIfFailed,
		commandToRun,
	)
	commandLog.Output.SetMaxLines(maxOutputLines)
	cmds.entries = append(cmds.entries, commandLog)

	return commandLog
}

func (pLog *PhaseLog) Clear() {
	if pLog == nil {
		return
	}

	pLog.CommandLogs.reset()
	pLog.TimeAndState.Clear()
}
