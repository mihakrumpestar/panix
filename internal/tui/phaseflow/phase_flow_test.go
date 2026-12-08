package phaseflow

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/flow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	target := buffer.NewLinesBuf()

	defer target.Release()

	target.WriteString("existing line")
	phaseFlow.RenderInto(target, 200)
	assert.Equal(t, []flow.PhaseData{{Failed: 1}, {Running: 2}, {}, {Done: 2}}, phaseFlow.data)
	require.Greater(t, target.Len(), 4)
	assert.Equal(t, "existing line", string(target.Line(0)))
	assert.Contains(t, string(target.Line(1)), string(phaseFlowHeader))
	assert.Empty(t, target.Line(2))
	assert.Empty(t, target.Line(target.Len()-1))

	// Counts from the previous frame must not leak into the next.
	fleetI.CacheMachineInfos = fleetI.CacheMachineInfos[:1]

	target.Reset()

	phaseFlow.RenderInto(target, 200)
	assert.Equal(t, []flow.PhaseData{{Failed: 1}, {}, {}, {}}, phaseFlow.data)
}

func TestRenderEmptyPhases(t *testing.T) {
	t.Parallel()

	phaseFlow := New(&fleet.Fleet{}, theme.DefaultTheme(), nil)
	target := buffer.NewLinesBuf()

	defer target.Release()

	phaseFlow.RenderInto(target, 200)
	assert.Zero(t, target.Len())

	target.WriteString("existing line")
	phaseFlow.RenderInto(target, 200)
	assert.Equal(t, "existing line", buffer.LinesBufToStringForTests(target))
}
