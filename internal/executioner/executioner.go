package executioner

import (
	"context"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logger"
	logs_command "github.com/mihakrumpestar/panix/internal/logs/command"
	log_sphase "github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

type Executioner struct {
	conf       ExecutionerConf
	phaseXpath xpath.Xpath
}

type ExecutionerConf struct {
	Ctx            context.Context
	Timeout        time.Duration
	DryRun         bool
	Xpath          xpath.Xpath
	Machine        *machine.Machine
	Phase          phase.Phase
	PhaseLog       *log_sphase.PhaseLog
	OnUpdateHook   func()
	MaxOutputLines uint64
	Timeouts       ExecutionerTimeouts
}

// ExecutionerTimeouts groups the operational timeout tunables used by
// disconnect/reconnect wait loops and SSH reachability checks.
type ExecutionerTimeouts struct {
	Disconnect      time.Duration
	Reconnect       time.Duration
	SSHReachability time.Duration
}

func NewExecutioner(conf ExecutionerConf) *Executioner {
	return &Executioner{
		conf:       conf,
		phaseXpath: conf.Xpath.NewXpathWithAppend(string(conf.Phase)),
	}
}

// SSHReachabilityTimeout returns the configured SSH reachability check timeout.
func (ex *Executioner) SSHReachabilityTimeout() time.Duration {
	return ex.conf.Timeouts.SSHReachability
}

// DryRun reports whether this executioner runs no commands.
func (ex *Executioner) DryRun() bool {
	return ex.conf.DryRun
}

// Exec

type ExecOptions struct {
	skipIfLocal           bool
	disableAutoSSHCommand bool
	trim                  bool
	localEnv              []string
	onFailure             func(*logs_command.CommandLog, error) error
	onSuccess             func(*logs_command.CommandLog) error
	onDryRun              func()
}

type ExecOption func(*ExecOptions)

func SkipIfLocal() ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.skipIfLocal = true
	}
}

func DisableAutoSSHCommand() ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.disableAutoSSHCommand = true
	}
}

// LocalEnv overlays the local subprocess environment with KEY=VALUE pairs
// without adding them to logged argv. It does not set the remote environment
// or affect lookup of the executable itself.
func LocalEnv(env ...string) ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.localEnv = append(excOpt.localEnv, env...)
	}
}

func OnFailure(f func(*logs_command.CommandLog, error) error) ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.onFailure = f
	}
}

func OnSuccess(f func(*logs_command.CommandLog) error) ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.onSuccess = f
	}
}

// OnDryRun is mandatory: every command that has OnSuccess must also provide OnDryRun.
func OnDryRun(f func()) ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.onDryRun = f
	}
}

// Trim enables output trimming for this command using the configured
// max output lines. Use for commands that can produce unbounded output
// (e.g. nix copy, nix build).
func Trim() ExecOption {
	return func(excOpt *ExecOptions) {
		excOpt.trim = true
	}
}

func collectExecOptions(opts []ExecOption) *ExecOptions {
	options := new(ExecOptions)
	for _, opt := range opts {
		opt(options)
	}

	return options
}

func validateExecOptions(opts *ExecOptions) error {
	if opts.onSuccess != nil && opts.onDryRun == nil {
		return errors.New("OnDryRun is mandatory when OnSuccess is provided - every command with OnSuccess must handle dry-run mode")
	}

	return nil
}

func (ex *Executioner) Exec(description, statusIfRunning, statusIfFailed string, commandWithArgs []string, opts ...ExecOption) error {
	options := collectExecOptions(opts)
	machine := ex.conf.Machine

	noMachineOrLocal := machine == nil || machine.GetActiveSSH().IsLocal()
	if noMachineOrLocal && options.skipIfLocal {
		return nil
	}

	if !noMachineOrLocal && !options.disableAutoSSHCommand {
		commandWithArgs = sshCommandWithArgs(machine.GetActiveSSH(), commandWithArgs)
	}

	err := validateExecOptions(options)
	if err != nil {
		return err
	}

	return ex.shellStream(description, statusIfRunning, statusIfFailed, commandWithArgs, options)
}

func (ex *Executioner) ExecFn(description, statusIfRunning, statusIfFailed string, execFunc func(*logs_command.CommandLog) error) error {
	run, endLog := ex.startLoggedExecution(description, statusIfRunning, statusIfFailed, nil, nil)
	defer endLog()

	if !ex.conf.DryRun {
		run.result = execFunc(run.log)
	}

	return run.result
}

// loggedExecution keeps the result for the timer separate from the returned
// error. In particular, a PTY startup error is returned but not logged as
// a process result.
type loggedExecution struct {
	log    *logs_command.CommandLog
	opts   *ExecOptions
	result error
}

func (ex *Executioner) startLoggedExecution(
	description, statusIfRunning, statusIfFailed string,
	displayArgv []string,
	opts *ExecOptions,
) (*loggedExecution, func()) {
	var maxOutputLines uint64
	if opts != nil && opts.trim {
		maxOutputLines = ex.conf.MaxOutputLines
	}

	commandLog := ex.conf.PhaseLog.NewCommand(
		ex.phaseXpath, description, statusIfRunning, statusIfFailed, displayArgv, maxOutputLines,
	)
	commandLog.TimeAndState.StartTimer()

	ctx := log.With().
		Str("xpath", ex.conf.Xpath.String()).
		Any("phase", ex.conf.Phase).
		Str("description", description)
	if commandLog.Command.Len() > 0 {
		ctx = ctx.Str("command", commandLog.Command.String())
	}

	sublog := ctx.Logger()

	sublog.Info().Str("event", "command_start").Str("status_running", statusIfRunning).Msg("command started")

	run := &loggedExecution{log: commandLog, opts: opts}

	return run, func() {
		commandLog.TimeAndState.EndTimerWithError(run.result)
		duration, _ := commandLog.TimeAndState.Load().Duration()

		logger.ResultEvent(sublog, "command finished", run.result, func(event *zerolog.Event) {
			event.Str("event", "command_end").Dur("duration", duration).
				Str("output", string(style.StripANSI(commandLog.Output.Bytes())))
		})

		ex.conf.OnUpdateHook()
	}
}

// runProcess publishes the running log before the dry-run handler or any process
// starts. Entering this step does not itself set the logged result.
func (ex *Executioner) runProcess(run *loggedExecution, execute func() error) error {
	ex.conf.OnUpdateHook()

	if !ex.conf.DryRun {
		return execute()
	}

	if run.opts.onDryRun != nil {
		run.opts.onDryRun()
	} else if run.opts.onSuccess != nil {
		return errors.New("OnDryRun is mandatory when OnSuccess is provided - please provide dry-run handling")
	}

	return nil
}

// finishProcess runs the result hook before ending the log. The timer records
// the hook's unwrapped result; only the returned error carries the status.
func (run *loggedExecution) finishProcess(err error, statusIfFailed string) error {
	switch {
	case err != nil && run.opts.onFailure != nil:
		err = run.opts.onFailure(run.log, err)
	case err == nil && run.opts.onSuccess != nil:
		err = run.opts.onSuccess(run.log)
	}

	run.result = err

	return errors.Wrap(err, statusIfFailed)
}
