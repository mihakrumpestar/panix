package commands_workflow

import (
	"context"

	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/tui"
	"github.com/pkg/errors"
)

func runWorkflow(ctx *kong.Context, commandPhases []phase.Phase, prepare func(*config.Config) error) error {
	conf, err := config.LoadConfig(flags.NewArgs(ctx), false)
	if err != nil {
		return errors.Wrap(err, "failed to load config")
	}

	if prepare != nil {
		err = prepare(conf)
		if err != nil {
			return err
		}
	}

	conf.Phases, err = phase.ApplySkips(commandPhases, conf.Flags.SkipPhases)
	if err != nil {
		return errors.Wrap(err, "invalid phases")
	}

	conf.FilterOutUnusedPhases()

	if conf.Flags.Output != flags.OutputModeTui {
		return errors.Wrap(tui.NewHeadless(context.Background(), conf), "headless error")
	}

	return errors.Wrap(tui.New(context.Background(), conf, false), "TUI error")
}
