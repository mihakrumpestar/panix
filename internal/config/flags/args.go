package flags

import (
	"os"
	"reflect"
	"slices"

	"github.com/alecthomas/kong"
	"github.com/pkg/errors"
)

// EnvPrefix is the namespace used by Kong for Panix flag environment variables.
const EnvPrefix = "PANIX"

// Args contains invocation arguments and any CLI or environment overrides.
type Args struct {
	Config      string
	Generation  int
	TagOverride []string // nil uses saved tags; an empty slice selects all enabled targets.

	overrides map[string]any
}

// NewArgs captures the selected command's parsed arguments.
//
//nolint:forcetypeassert // ConfigFlags, RollbackFlags, and TargetFlags define the invocation flag types.
func NewArgs(ctx *kong.Context) Args {
	args := Args{overrides: make(map[string]any)}
	cliFlags := make(map[*kong.Flag]bool)

	// Kong already handled precedence and repeated flags. Track CLI presence
	// separately so an explicitly provided zero value still overrides Nix.
	for _, element := range ctx.Path {
		if element.Flag != nil && !element.Resolved {
			cliFlags[element.Flag] = true
		}
	}

	envIsSet := func(name string) bool {
		_, ok := os.LookupEnv(name)

		return ok
	}

	for _, flag := range ctx.Flags() {
		switch flag.Name {
		case "config":
			args.Config = ctx.FlagValue(flag).(string)

			continue
		case "gen":
			args.Generation = ctx.FlagValue(flag).(int)

			continue
		}

		if !cliFlags[flag] && !slices.ContainsFunc(flag.Envs, envIsSet) {
			continue
		}

		value := ctx.FlagValue(flag)
		if flag.Name == "tags" {
			// A present empty environment value can be a nil slice in Kong.
			args.TagOverride = append([]string{}, value.([]string)...)
		} else {
			args.overrides[flag.Name] = value
		}
	}

	return args
}

// Resolve applies the explicitly provided CLI or environment values to the
// saved workflow options. Target tags are already resolved by Nix.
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
