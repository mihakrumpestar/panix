package flags

import (
	"os"
	"reflect"

	"github.com/alecthomas/kong"
	"github.com/pkg/errors"
)

// EnvPrefix is the namespace used by Kong for Panix flag environment variables.
const EnvPrefix = "PANIX"

// Args contains invocation arguments and any CLI or environment overrides.
type Args struct {
	Config     string
	Generation int

	overrides map[string]any
}

// NewArgs captures the selected command's parsed arguments.
func NewArgs(ctx *kong.Context, configPath string, generation int) Args {
	overrides := make(map[string]any)

	// Kong already handled precedence and repeated flags. Check presence
	// separately so an explicitly provided zero value still overrides Nix.
	for _, element := range ctx.Path {
		if element.Flag != nil && !element.Resolved {
			overrides[element.Flag.Name] = ctx.FlagValue(element.Flag)
		}
	}

	for _, flag := range ctx.Flags() {
		if _, ok := overrides[flag.Name]; ok {
			continue
		}

		for _, env := range flag.Envs {
			if _, ok := os.LookupEnv(env); ok {
				overrides[flag.Name] = ctx.FlagValue(flag)

				break
			}
		}
	}

	return Args{
		Config:     configPath,
		Generation: generation,
		overrides:  overrides,
	}
}

// Resolve applies the explicitly provided CLI or environment values to the
// saved workflow options.
func Resolve(saved WorkflowOptions, args Args) (Flags, error) {
	effective := Flags{
		ConfigFlags:     ConfigFlags{Config: args.Config},
		WorkflowOptions: saved,
		RollbackFlags:   RollbackFlags{Generation: args.Generation},
	}
	if len(args.overrides) == 0 {
		return effective, nil
	}

	// Build only the model: parsing or resetting it would replace saved values.
	model, err := kong.New(&effective.WorkflowOptions, kong.NoDefaultHelp())
	if err != nil {
		return Flags{}, errors.Wrap(err, "build workflow flag model")
	}

	for _, dest := range model.Model.Flags {
		source, ok := args.overrides[dest.Name]
		if !ok {
			continue
		}

		value := reflect.ValueOf(source)
		if !dest.Target.CanSet() || !value.IsValid() || value.Type() != dest.Target.Type() {
			return Flags{}, errors.Errorf("incompatible value for workflow flag %s", dest.ShortSummary())
		}

		dest.Target.Set(value)
	}

	return effective, nil
}
