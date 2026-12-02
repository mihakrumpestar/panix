package commands_workflow

import (
	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type InspectCmd struct {
	flags.WorkflowFlags
}

func (c *InspectCmd) Run(ctx *kong.Context) error {
	commandPhases := []phase.Phase{phase.Inspect}

	return runWorkflow(ctx, c.Config, 0, commandPhases, nil)
}
