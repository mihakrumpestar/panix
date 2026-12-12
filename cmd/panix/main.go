package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"reflect"
	"strconv"

	"github.com/alecthomas/kong"
	kongcompletion "github.com/jotaen/kong-completion"
	"github.com/mihakrumpestar/panix/gen"
	commands_standalone "github.com/mihakrumpestar/panix/internal/commands/standalone"
	commands_workflow "github.com/mihakrumpestar/panix/internal/commands/workflow"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/pkg/errors"
	"github.com/posener/complete"
)

//nolint:lll
type cliCmd struct {
	Version kong.VersionFlag `name:"version" help:"Show version"`

	Init     commands_standalone.InitCmd        `cmd:"" help:"Initialize a new panix configuration file"`
	Config   commands_standalone.ConfigCmd      `cmd:"" help:"Work with the Panix project config"`
	Eval     commands_standalone.ClosureEvalCmd `cmd:"" help:"Evaluate selected derivations without building them"`
	Snapshot commands_standalone.SnapshotCmd    `cmd:"" help:"View snapshot in TUI"`

	Inspect  commands_workflow.InspectCmd  `cmd:"" help:"Inspect machines"`
	Build    commands_workflow.BuildCmd    `cmd:"" help:"Build closures"`
	Deploy   commands_workflow.DeployCmd   `cmd:"" help:"Do full workflow (inspect -> bootstrap -> build -> transfer -> secrets -> activate)"`
	Secrets  commands_workflow.SecretsCmd  `cmd:"" help:"Deploy secrets to machines"`
	Rollback commands_workflow.RollbackCmd `cmd:"" help:"Rollback to a previous generation, use optional --gen=NUMBER flag (default is -1)"`

	HardwareConfig commands_workflow.HardwareConfigCmd `cmd:"" help:"Generate only the hardware config"`

	Completion kongcompletion.Completion `cmd:"" help:"Print shell code for initializing tab completion (bash, zsh, fish)"`
}

func main() {
	args := []string{"--help"}
	if len(os.Args) > 1 {
		args = os.Args[1:]
	}

	parser := kong.Must(&cliCmd{},
		kong.Name("panix"),
		kong.Description("Universal Nix Deployment Orchestrator"),
		kong.Vars{"version": gen.Version()},
		kong.DefaultEnvars(flags.EnvPrefix),
		kong.PostBuild(showWorkflowDefaults),
	)

	// Register walks the entire CLI model before the completer checks COMP_LINE.
	if os.Getenv("COMP_LINE") != "" {
		registerCompletion(parser)
	}

	ctx, err := parser.Parse(args)
	parser.FatalIfErrorf(err)

	ctx.FatalIfErrorf(ctx.Run())
}

func registerCompletion(parser *kong.Kong) {
	phases := phase.PhasesInOrder()

	phaseNames := make([]string, len(phases))
	for i, p := range phases {
		phaseNames[i] = string(p)
	}

	kongcompletion.Register(parser, kongcompletion.WithPredictors(map[string]complete.Predictor{
		"file":            complete.PredictFiles("*"),
		"nix-file":        complete.PredictFiles("*.nix"),
		"json-file":       complete.PredictFiles("*.json"),
		"log-file":        complete.PredictFiles("*.log"),
		"dir":             complete.PredictDirs("*"),
		"phase":           complete.PredictSet(phaseNames...),
		"activation-mode": complete.PredictSet(installable.ActivationModes()...),
		"output-mode": complete.PredictSet(
			string(flags.OutputModeTui),
			string(flags.OutputModeConsole),
			string(flags.OutputModeJSON),
		),
	}))
}

// Use placeholders, not Kong defaults: the saved flags are resolved by the Nix schema.
func showWorkflowDefaults(parser *kong.Kong) error {
	var defaults map[string]jsontext.Value

	err := json.Unmarshal([]byte(nixconfig.WorkflowDefaultsJSON()), &defaults)
	if err != nil {
		return errors.Wrap(err, "decode embedded workflow defaults")
	}

	err = kong.Visit(parser.Model, func(node kong.Visitable, next kong.Next) error {
		flag, ok := node.(*kong.Flag)
		if !ok || flag.HasDefault {
			return next(nil)
		}

		switch raw := defaults[flag.Name]; raw.Kind() {
		case jsontext.KindString:
			var value string

			decodeErr := json.Unmarshal(raw, &value)
			if decodeErr != nil {
				return errors.Wrapf(decodeErr, "decode default for %s", flag.Name)
			}

			// Quote actual strings, not durations serialized as strings by Nix.
			if flag.Target.Kind() == reflect.String {
				value = strconv.Quote(value)
			}

			flag.PlaceHolder = value
		case jsontext.KindNumber:
			flag.PlaceHolder = raw.String()
		}

		return next(nil)
	})

	return errors.Wrap(err, "set workflow help placeholders")
}
