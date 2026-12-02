package command

import (
	"strconv"
	"sync/atomic"

	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/redact"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// commandEpoch identifies each CommandLog instance for display cache keys. It
// never resets, so a retry that recreates a command at the same xpath cannot
// alias the previous attempt and reuse its cached output.
var commandEpoch atomic.Uint64

type CommandLog struct {
	Description     string          `json:"description,omitempty"`
	StatusIfRunning string          `json:"-"`
	StatusIfFailed  string          `json:"-"`
	Command         *buffer.LineBuf `json:"command,omitempty"`

	Output         *buffer.LinesBufVer                    `json:"output"`
	TimeAndState   *atomictimeandstate.AtomicTimeAndState `json:"time_and_state,omitempty"`
	PendingNewline bool                                   `json:"-"`
	CarriageReturn bool                                   `json:"-"` // cursor at column 0 after trailing \r

	Xpath       xpath.Xpath `json:"xpath,omitzero"`
	LabelXpath  xpath.Xpath `json:"-"`
	OutputXpath xpath.Xpath `json:"-"`
	ErrorXpath  xpath.Xpath `json:"-"`

	epoch uint64
}

// NewCommandLog builds a command log whose xpath is unique within its phase.
// ordinal is the command's position in the phase log: descriptions repeat
// (an activation followed by its automatic rollback activation), so the
// description alone is not a unique identity.
func NewCommandLog(phaseXpath xpath.Xpath, ordinal int, description, statusIfRunning, statusIfFailed string, command []string) *CommandLog {
	cmdXpath := phaseXpath.NewXpathWithAppend(strconv.Itoa(ordinal), description)

	commandLog := &CommandLog{
		Description:     description,
		StatusIfRunning: statusIfRunning,
		StatusIfFailed:  statusIfFailed,
		Command:         joinCommand(command),

		Output:       buffer.NewLinesBufVer(),
		TimeAndState: atomictimeandstate.New(),

		Xpath: cmdXpath,
		epoch: commandEpoch.Add(1),
	}

	commandLog.initDerivedXpaths()

	return commandLog
}

// Epoch returns the instance identity of this command log. It is stable for the
// life of the instance and unique across retries that reuse the same xpath.
func (cl *CommandLog) Epoch() uint64 {
	return cl.epoch
}

// PostUnmarshalInit recomputes the derived xpaths that json:"-" omits; call it
// after JSON deserialization.
func (cl *CommandLog) PostUnmarshalInit() {
	cl.initDerivedXpaths()
}

func (cl *CommandLog) initDerivedXpaths() {
	cl.LabelXpath = cl.Xpath.NewXpathWithAppend("label")
	cl.OutputXpath = cl.Xpath.NewXpathWithAppend("output")
	cl.ErrorXpath = cl.Xpath.NewXpathWithAppend("error")
}

// joinCommand renders argv as a space-joined line. The SSH transport
// pre-quotes its elements (pkg/shellquote), so the log adds no quotes of its
// own: re-quoting would double them and render ssh lines unparseable.
//
// Environment values are redacted for display only. joinCommand never changes
// the argv used for execution; it is the single point where argv becomes the
// log/display string, so zerolog and CommandLog both receive the redacted form.
func joinCommand(cmd []string) *buffer.LineBuf {
	lineBuf := buffer.NewLineBuf()

	for index, arg := range redact.Argv(cmd) {
		if index > 0 {
			lineBuf.WriteByte(' ')
		}

		lineBuf.WriteString(arg)
	}

	return lineBuf
}
