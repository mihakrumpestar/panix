package flags

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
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
	Config string `json:"config" short:"c" help:"Config file" default:"panix.nix" completion-predictor:"nix-file"`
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

	Output OutputMode `json:"output" name:"output-mode" help:"Output mode: tui, console, json (default: tui when stdout is a terminal, console otherwise)" completion-predictor:"output-mode"`

	RequireAllSuccess bool `json:"requireAllSuccess,omitzero" help:"Abort if any task fails, primarily for CI/CD ('retry' and 'restart' keybinds are disabled in this mode)"`
	ExitOnComplete    bool `json:"exitOnComplete,omitzero" help:"Exit TUI on completion"`

	DryRun            bool   `json:"dryRun,omitzero" help:"Preview deployment commands without running them"`
	DryRunWithInspect bool   `json:"dryRunWithInspect,omitzero" help:"Run Inspect, which can write hardware config, and preview the remaining phases"`
	OutLinks          bool   `json:"outLinks,omitzero" help:"Create GC root outlinks for built installables (like 'nix build --out-link') under <flake>/<output-type>/<name> in the --out-links-dir directory. Nix skips outlinks for remote (non-local) build stores"`
	OutLinksDir       string `json:"outLinksDir,omitempty" help:"Directory for build outlinks" completion-predictor:"dir"`

	Logging         `json:"logging"` //nolint:embeddedstructfieldcheck
	Snapshot        `json:"snapshot" embed:"" prefix:"snapshot."`
	Tui             `json:"tui" embed:"" prefix:"tui."`
	profile.Profile `json:"profile" embed:"" prefix:"profile."`
	Runtime         `json:"runtime" embed:"" prefix:"runtime."`
}

//nolint:lll
type TargetFlags struct {
	Tags    []string `json:"tags,omitempty" short:"t" help:"Filter machines by tags (flakes, installables (output type and attribute name) and machine names are already registered as tags)"`
	Timeout Duration `json:"timeout,omitzero" help:"Timeout per command (eg. '1h', '1m15s')"`
}

//nolint:lll
type EvalFlags struct {
	ValidateFlags
	TargetFlags

	SkipPhases           []phase.Phase  `json:"skipPhases,omitempty" short:"s" help:"Declare phases to skip (not all phases can be skipped)" completion-predictor:"phase"`
	ActivationMode       ActivationMode `json:"activationMode" help:"Activation mode override. Use a single value (e.g. 'test') or semicolon-separated TYPE=MODE pairs (e.g. 'nixosConfigurations=test'). Only presets with supported modes pass it to the activation command." completion-predictor:"activation-mode"`
	LocalMachineHostname string         `json:"localMachineHostname,omitempty" help:"Hostname of the machine that is local (won't use ssh to connect to it) (default: your deployment machine hostname)"`
}

//nolint:lll
type RollbackFlags struct {
	Generation int `name:"gen" json:"rollbackGeneration,omitzero" help:"0=current generation, -N=current generation number minus N, N=specific generation" default:"-1"`
}

// Flags contains resolved workflow options and invocation metadata.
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
	Flakes           bool `json:"flakes,omitzero" help:"Validate flake URLs and configuration keys"`
	BootstrapSecrets bool `json:"bootstrapSecrets,omitzero" help:"Validate that bootstrap disk encryption key local paths exist on disk"`
}

//nolint:lll
type Tui struct {
	ShowAllBuildLogs       bool   `json:"showAllBuildLogs,omitzero" help:"Show all build logs in TUI (keybind h)"`
	ShowActiveOnly         bool   `json:"showActiveOnly,omitzero" help:"Show only running or errored logs in TUI build logs (keybind a)"`
	ShowCommandsInLabels   bool   `json:"showCommandsInLabels,omitzero" help:"Show raw commands instead of descriptions as labels in build logs (keybind c)"`
	CommandOutputMaxHeight int    `json:"commandOutputMaxHeight" help:"Maximum height for command labels and outputs viewports in TUI"`
	CommandOutputMaxLines  uint64 `json:"commandOutputMaxLines" help:"Maximum output lines to keep per command in TUI (older lines are trimmed from the front in batches)"`
	Theme                  string `json:"theme,omitempty" help:"TUI color theme name"`
	ThemesFile             string `json:"themesFile,omitempty" help:"Path to the Nix themes file (default: ./panix-themes.nix)" completion-predictor:"nix-file"`
}

type Snapshot struct {
	Dir     string `json:"dir" help:"Directory to save snapshots" completion-predictor:"dir"`
	OnRetry bool   `json:"onRetry,omitzero" help:"Take snapshot before retry"`
	OnExit  bool   `json:"onExit,omitzero" help:"Take snapshot on exit"`
}

//nolint:lll
type Logging struct {
	Log              bool      `json:"log,omitzero" short:"l" help:"Enable logging to file"`
	LogFile          string    `json:"logFile,omitempty" help:"Log file path (epoch timestamp appended before .log)" completion-predictor:"log-file"`
	Debug            bool      `json:"debug,omitzero" short:"d" help:"Debug mode (enables logging)"`
	ProgressInterval *Duration `json:"progressInterval,omitzero" prefix:"logging." help:"Interval between progress logs in console and JSON modes (0s disables)"`
}

//nolint:lll
type Runtime struct {
	MaxConcurrency         uint     `json:"maxConcurrency" help:"Maximum concurrent workers in the worker pool (0 = unlimited)"`
	DisconnectTimeout      Duration `json:"disconnectTimeout,omitzero" help:"Timeout for waiting for SSH to go offline during reboot or in waitForOffline hooks"`
	ReconnectTimeout       Duration `json:"reconnectTimeout,omitzero" help:"Timeout for waiting for SSH to come online after reboot or in waitForOnline hooks"`
	SSHReachabilityTimeout Duration `json:"sshReachabilityTimeout,omitzero" help:"TCP dial timeout for SSH reachability probe"`
	FlakeValidationTimeout Duration `json:"flakeValidationTimeout,omitzero" help:"Timeout for nix flake metadata/eval during validation"`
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

func (d *Duration) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindString {
		token, err := dec.ReadToken()
		if err != nil {
			return errors.Wrap(err, "decode duration string")
		}

		return d.UnmarshalText([]byte(token.String()))
	}

	return errors.Wrap(json.UnmarshalDecode(dec, (*int64)(d)), "decode duration nanoseconds")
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
