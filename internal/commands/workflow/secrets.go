package commands_workflow

import (
	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/phase"
)

type SecretsCmd struct {
	flags.WorkflowFlags
}

func (c *SecretsCmd) Run(ctx *kong.Context) error {
	commandPhases := []phase.Phase{phase.Inspect, phase.Secrets}

	return runWorkflow(ctx, c.Config, 0, commandPhases, nil)
}
