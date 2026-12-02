package flags

import (
	"encoding/json"
	"os"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/profile"
	"github.com/pkg/errors"
)

type OutputMode string

const (
	OutputModeTui     OutputMode = "tui"     // interactive TUI
	OutputModeConsole OutputMode = "console" // human-readable log output to stdout
	OutputModeJSON    OutputMode = "json"    // JSON log output to stdout
)

type ConfigFlags struct {
	Config string `json:"config" short:"c" help:"Config file" validate:"required,filepath" default:"panix.nix" completion-predictor:"nix-file"`
}

// WorkflowFlags is the grammar for commands that run a workflow.
type WorkflowFlags struct {
	ConfigFlags
	WorkflowOptions
}

// WorkflowOptions are shared by the CLI, evaluated projects, and snapshots.
//
//nolint:lll
type WorkflowOptions struct {
	EvalFlags

	Output OutputMode `json:"output" name:"output-mode" help:"Output mode: tui, console, json (default: tui when stdout is a terminal, console otherwise)" validate:"omitempty,oneof=tui console json" completion-predictor:"output-mode"`

	RequireAllSuccess bool `json:"require_all_success,omitempty" help:"Abort if any task fails, primarily for CI/CD ('retry' and 'restart' keybinds are disabled in this mode)"`
	ExitOnComplete    bool `json:"exit_on_complete,omitempty" help:"Exit TUI on completion"`

	DryRun            bool   `json:"dry_run,omitempty" help:"Show what would be done without executing"`
	DryRunWithInspect bool   `json:"dry_run_with_inspect,omitempty" help:"Show what would be done without executing, but with real inspect query"`
	OutLinks          bool   `json:"out_links,omitempty" help:"Create GC root outlinks for built installables (like 'nix build --out-link') in out_links_dir, structured as <flake>/<output_type>/<name>. Nix skips outlinks for remote (non-local) build stores"`
	OutLinksDir       string `json:"out_links_dir,omitempty" help:"Directory for build outlinks" completion-predictor:"dir"`

	Logging         `json:"logging"` //nolint:embeddedstructfieldcheck
	Snapshot        `json:"snapshot" embed:"" prefix:"snapshot."`
	Tui             `json:"tui" embed:"" prefix:"tui."`
	profile.Profile `json:"profile" embed:"" prefix:"profile."`
	Runtime         `json:"runtime" embed:"" prefix:"runtime."`
}

//nolint:lll
type TargetFlags struct {
	Tags    []string `json:"tags,omitempty" short:"t" help:"Filter machines by tags (flakes, installables (output type and attribute name) and machine names are already registered as tags)"`
	Timeout Duration `json:"timeout,omitempty" help:"Timeout per command (eg. '1h', '1m15s')"`
}

//nolint:lll
type EvalFlags struct {
	ValidateFlags
	TargetFlags

	SkipPhases           []phase.Phase  `json:"skip_phases,omitempty" short:"s" help:"Declare phases to skip (not all phases can be skipped)" completion-predictor:"phase"`
	ActivationMode       ActivationMode `json:"activation_mode" help:"Activation mode override. Bare value (e.g. 'test') applies to all types. Per-type: 'nixosConfigurations=test;homeConfigurations=switch'" completion-predictor:"activation-mode"`
	LocalMachineHostname string         `json:"local_machine_hostname,omitempty" help:"Hostname of the machine that is local (won't use ssh to connect to it) (default: your deployment machine hostname)"`
}

//nolint:lll
type RollbackFlags struct {
	Generation int `name:"gen" json:"rollback_generation,omitempty" help:"0=current generation, -N=Nth before current, N=specific generation" default:"-1"`
}

// Flags contains resolved workflow options and retains the snapshot format.
type Flags struct {
	ConfigFlags
	WorkflowOptions
	RollbackFlags
}

type ValidateFlags struct {
	Validate Validate `json:"validate" embed:"" prefix:"validate." help:"Validator settings"`
}

//nolint:lll
type Validate struct {
	Flakes           bool `json:"flakes,omitempty" help:"Validate flake URLs and configuration keys"`
	BootstrapSecrets bool `json:"bootstrap_secrets,omitempty" help:"Validate that bootstrap disk encryption key local paths exist on disk"`
}

//nolint:lll
type Tui struct {
	ShowAllBuildLogs       bool   `json:"show_all_build_logs,omitempty" help:"Show all build logs in TUI (keybind h)"`
	ShowActiveOnly         bool   `json:"show_active_only,omitempty" help:"Show only running or errored logs in TUI build logs (keybind a)"`
	ShowCommandsInLabels   bool   `json:"show_commands_in_labels,omitempty" help:"Show raw commands instead of descriptions as labels in build logs (keybind c)"`
	CommandOutputMaxHeight int    `json:"command_output_max_height" help:"Maximum height for command labels and outputs viewports in TUI"`
	CommandOutputMaxLines  uint64 `json:"command_output_max_lines" help:"Maximum output lines to keep per command in TUI (older lines are trimmed from the front in batches)"`
	Theme                  string `json:"theme,omitempty" help:"TUI color theme name"`
	ThemesFile             string `json:"themes_file,omitempty" help:"Path to the Nix themes file (default: ./panix-themes.nix)" completion-predictor:"nix-file"`
}

type Snapshot struct {
	Dir     string `json:"dir" help:"Directory to save snapshots" validate:"omitempty,dir_shape" completion-predictor:"dir"`
	OnRetry bool   `json:"on_retry,omitempty" help:"Take snapshot before retry"`
	OnExit  bool   `json:"on_exit,omitempty" help:"Take snapshot on exit"`
}

//nolint:lll
type Logging struct {
	Log              bool      `json:"log,omitempty" short:"l" help:"Enable logging to file"`
	LogFile          string    `json:"log_file,omitempty" help:"Log file path (epoch timestamp appended before .log)" validate:"omitempty,filepath" completion-predictor:"log-file"`
	Debug            bool      `json:"debug,omitempty" short:"d" help:"Debug mode (enables logging)"`
	ProgressInterval *Duration `json:"progress_interval,omitempty" prefix:"logging." help:"Interval between progress logs in console and JSON modes (0s disables)" validate:"omitnil,gte=0"`
}

//nolint:lll
type Runtime struct {
	MaxConcurrency         uint     `json:"max_concurrency" help:"Maximum concurrent workers in the worker pool (0 = unlimited)"`
	DisconnectTimeout      Duration `json:"disconnect_timeout,omitempty" help:"Timeout for waiting for a host to disconnect during reboot (e.g. '5s', '10m')" validate:"ne=0"`
	ReconnectTimeout       Duration `json:"reconnect_timeout,omitempty" help:"Timeout for waiting for a host to reconnect after reboot (e.g. '10s', '20m')" validate:"ne=0"`
	SSHReachabilityTimeout Duration `json:"ssh_reachability_timeout,omitempty" help:"TCP dial timeout for SSH reachability probe" validate:"ne=0"`
	FlakeValidationTimeout Duration `json:"flake_validation_timeout,omitempty" help:"Timeout for nix flake metadata/eval during validation" validate:"ne=0"`
}

// Duration accepts duration strings from the CLI and evaluated Nix config.
// Snapshots still encode it as integer nanoseconds and can read either form.
type Duration time.Duration

func (d Duration) Duration() time.Duration {
	return time.Duration(d)
}

func (d Duration) String() string {
	return d.Duration().String()
}

func (d *Duration) UnmarshalText(text []byte) error {
	value, err := time.ParseDuration(string(text))
	if err != nil {
		return errors.Wrapf(err, "expected duration but got %q", text)
	}

	*d = Duration(value)

	return nil
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	if len(data) != 0 && data[0] == '"' {
		var text string

		err := json.Unmarshal(data, &text)
		if err != nil {
			return errors.Wrap(err, "decode duration string")
		}

		return d.UnmarshalText([]byte(text))
	}

	type nanoseconds Duration

	return errors.Wrap(json.Unmarshal(data, (*nanoseconds)(d)), "decode duration nanoseconds")
}

func (f *Flags) DefaultIfNoTTY() {
	if f.Output == "" {
		if !IsTerminal() {
			f.Output = OutputModeConsole
		} else {
			f.Output = OutputModeTui
		}
	}

	if f.Output != OutputModeTui {
		f.ExitOnComplete = true
	}
}

// Helpers

func IsTerminal() bool {
	fd := os.Stdout.Fd()

	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}
