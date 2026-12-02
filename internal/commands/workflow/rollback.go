package commands_workflow

import (
	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type RollbackCmd struct {
	flags.RollbackFlags
	flags.WorkflowFlags
}

func (c *RollbackCmd) Run(ctx *kong.Context) error {
	commandPhases := []phase.Phase{phase.Inspect, phase.Rollback}

	return runWorkflow(ctx, c.Config, c.Generation, commandPhases, nil)
}
