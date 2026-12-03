package phaseflow

import (
	"slices"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/logs/stats"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/flow"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
)

type Selected struct {
	Phase string `json:"phase,omitempty"`
	Index int    `json:"index"`
}

type PhaseFlow struct {
	fleet    *fleet.Fleet
	scheme   *theme.Theme
	pf       *flow.PhaseFlow
	phases   []phase.Phase
	Selected Selected
	content  *buffer.LinesBuf
	data     []flow.PhaseData
}

var phaseFlowHeader = []byte("=== Phase Flow ===")

func New(fleet *fleet.Fleet, scheme *theme.Theme, workflowPhases []phase.Phase) *PhaseFlow {
	names := make([]string, 0, len(workflowPhases)+1)
	for _, p := range workflowPhases {
		names = append(names, strings.ToUpper(p.String()))
	}

	names = append(names, "DONE")

	phaseFlow := flow.New().
		Phases(names...).
		SetZonePrefix("phase-status")

	phaseFlowState := &PhaseFlow{
		fleet:    fleet,
		pf:       phaseFlow,
		phases:   workflowPhases,
		Selected: Selected{Index: -1},
		content:  buffer.NewLinesBuf(),
		data:     make([]flow.PhaseData, len(names)),
	}
	phaseFlowState.ApplyTheme(scheme)

	return phaseFlowState
}

// ApplyTheme re-applies the flow styles derived from the given theme.
func (p *PhaseFlow) ApplyTheme(scheme *theme.Theme) {
	p.scheme = scheme
	p.pf.ApplyTheme(flowStyles(scheme))
}

// flowStyles derives the flow styles from the theme.
func flowStyles(scheme *theme.Theme) flow.Styles {
	return flow.Styles{
		GradientRunning: flow.GradientPairFromColors(scheme.PhaseStatus.Running[0], scheme.PhaseStatus.Running[1]),
		GradientFailed:  flow.GradientPairFromColors(scheme.PhaseStatus.Failed[0], scheme.PhaseStatus.Failed[1]),
		GradientDone:    flow.GradientPairFromColors(scheme.PhaseStatus.Done[0], scheme.PhaseStatus.Done[1]),
		GradientDefault: flow.GradientPairFromColors(scheme.PhaseStatus.Default[0], scheme.PhaseStatus.Default[1]),
		Pill:            scheme.PhaseStatus.Pill.Style,
		Status: flow.StatusStyles{
			Running: scheme.Status.Running.Style,
			Failed:  scheme.Status.Failed.Style,
			Done:    scheme.Status.OK.Style,
		},
		StatusSeparator: scheme.Table.Border.Style,
		Arrow:           scheme.Table.Border.Style,
		PhaseArrow:      scheme.Chars.PhaseArrowBytes,
		SelectionBg:     scheme.Table.SelectionHighlightBackground.Style.GetBackground(),
	}
}

// Render renders the phase flow and returns the output buffer.
func (p *PhaseFlow) Render(width int) *buffer.LinesBuf {
	p.content.Reset()

	if len(p.phases) == 0 {
		return p.content
	}

	p.updateCounts()
	p.pf.Width(width).SetDataNoCopy(p.data)

	p.scheme.Header.Title.Style.RenderLineInto(p.content, phaseFlowHeader)
	p.content.EmptyLine()
	p.content.AppendFrom(p.pf.Render())
	p.content.EmptyLine()

	return p.content
}

func (p *PhaseFlow) Reset() {
	p.pf.Reset()
	p.syncSelection()
}

func (p *PhaseFlow) HandleMouseClick(msg zeroterm.MouseClickMsg) bool {
	if p.pf.HandleMouseClick(msg) {
		p.syncSelection()

		return true
	}

	return false
}

func (p *PhaseFlow) HandleNavigation(key string, hasActiveInnerViewport bool) bool {
	if p.pf.HandleNavigation(key, hasActiveInnerViewport) {
		p.syncSelection()

		return true
	}

	return false
}

func (p *PhaseFlow) updateCounts() {
	clear(p.data)

	doneColumn := len(p.phases)
	rows := p.fleet.CacheMachineInfos

	for i := range rows {
		state := &rows[i].State
		if state.Phase == "" {
			continue
		}

		idx := slices.Index(p.phases, state.Phase)
		if idx < 0 {
			continue
		}

		switch state.Status {
		case stats.Running:
			p.data[idx].Running++
		case stats.Failed:
			p.data[idx].Failed++
		case stats.Done:
			if idx == doneColumn-1 {
				p.data[doneColumn].Done++
			}
		}
	}
}

func (p *PhaseFlow) syncSelection() {
	idx := p.pf.SelectedIndex()
	p.Selected.Index = idx

	if idx >= 0 {
		if idx < len(p.phases) {
			p.Selected.Phase = p.phases[idx].String()
		} else {
			p.Selected.Phase = "done"
		}
	} else {
		p.Selected.Phase = ""
	}
}
