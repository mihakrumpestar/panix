package phaseflow

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/tui/flow"
	"github.com/stretchr/testify/assert"
)

func TestRenderCountsFromMachineRows(t *testing.T) {
	t.Parallel()

	fleetI := &fleet.Fleet{}
	for _, state := range []machine.State{
		{Phase: phase.Inspect, Status: stats.Failed},
		{Phase: phase.Build, Status: stats.Running},
		{Phase: phase.Build, Status: stats.Running},
		{Phase: phase.Build, Status: stats.Done},
		{Phase: phase.Activate, Status: stats.Done},
		{Phase: phase.Activate, Status: stats.Done},
		{Phase: "unknown", Status: stats.Running},
		{Phase: "unknown", Status: stats.Done},
		{Status: stats.Failed},
		{},
	} {
		fleetI.CacheMachineInfos = append(fleetI.CacheMachineInfos, fleet.MachineInfo{State: state})
	}

	phases := []phase.Phase{phase.Inspect, phase.Build, phase.Activate}
	phaseFlow := New(fleetI, theme.DefaultTheme(), phases)
	phaseFlow.Render(200)
	assert.Equal(t, []flow.PhaseData{{Failed: 1}, {Running: 2}, {}, {Done: 2}}, phaseFlow.data)

	// Counts from the previous frame must not leak into the next.
	fleetI.CacheMachineInfos = fleetI.CacheMachineInfos[:1]

	phaseFlow.Render(200)
	assert.Equal(t, []flow.PhaseData{{Failed: 1}, {}, {}, {}}, phaseFlow.data)
}

func TestRenderEmptyPhases(t *testing.T) {
	t.Parallel()

	phaseFlow := New(&fleet.Fleet{}, theme.DefaultTheme(), nil)
	assert.Zero(t, phaseFlow.Render(200).Len())
}
