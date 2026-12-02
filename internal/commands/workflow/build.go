package commands_workflow

import (
	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type BuildCmd struct {
	flags.WorkflowFlags
}

func (c *BuildCmd) Run(ctx *kong.Context) error {
	commandPhases := []phase.Phase{phase.Build}

	return runWorkflow(ctx, c.Config, 0, commandPhases, nil)
}
