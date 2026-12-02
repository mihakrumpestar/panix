package commands_workflow

import (
	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type DeployCmd struct {
	flags.WorkflowFlags
}

func (c *DeployCmd) Run(ctx *kong.Context) error {
	commandPhases := []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Transfer, phase.Secrets, phase.Activate}

	return runWorkflow(ctx, c.Config, 0, commandPhases, nil)
}
