package flow

import (
	"slices"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/internal/selection"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
)

func (pf *PhaseFlow) Width(w int) *PhaseFlow {
	if w == pf.width {
		return pf
	}

	pf.width = w
	pf.outDirty = true

	return pf
}

func (pf *PhaseFlow) Phases(names ...string) *PhaseFlow {
	pf.phaseNames = make([][]byte, len(names))
	for i, n := range names {
		pf.phaseNames[i] = []byte(n)
	}

	pf.data = make([]PhaseData, len(names))
	pf.zoneIDs = nil
	pf.outDirty = true

	return pf
}

// Styles sets the style configuration. Alias of ApplyTheme, kept for the
// builder chain.
func (pf *PhaseFlow) Styles(s Styles) *PhaseFlow {
	return pf.ApplyTheme(s)
}

// ApplyTheme re-runs the styling step: stores the styles, recomputes the
// precomputed selected variants, and invalidates the render cache.
func (pf *PhaseFlow) ApplyTheme(s Styles) *PhaseFlow {
	pf.styles = s
	pf.styles.InitSelectedStyles()
	pf.outDirty = true

	return pf
}

func (pf *PhaseFlow) SetZonePrefix(prefix string) *PhaseFlow {
	pf.zonePrefix = prefix
	pf.zoneIDs = nil

	return pf
}

// SetData replaces the per-phase count data. The slice is copied internally.
// Does not set outDirty; isCacheValid() detects data changes via comparison.
func (pf *PhaseFlow) SetData(data []PhaseData) {
	pf.data = append(pf.data[:0], data...)
}

// SetDataNoCopy replaces the per-phase count data without copying.
// The caller must not retain or modify the slice after calling this.
func (pf *PhaseFlow) SetDataNoCopy(data []PhaseData) {
	pf.data = data
}

func (pf *PhaseFlow) SelectedIndex() int { return pf.selectedIndex }

func (pf *PhaseFlow) Deselect() {
	pf.setSelection(-1)
}

func (pf *PhaseFlow) Reset() { pf.Deselect() }

func (pf *PhaseFlow) HandleNavigation(key string, hasActiveInnerViewport bool) bool {
	return pf.setSelection(selection.Navigate(pf.selectedIndex, len(pf.phaseNames), key, hasActiveInnerViewport))
}

// HandleMouseClick checks if a mouse click landed on a phase cell and
// updates the selection accordingly. Clicking the already-selected phase
// toggles (deselects) it. Clicking outside any phase zone does NOT
// deselect, only an explicit re-click of the selected phase deselects.
// Returns true if the selection state was changed.
func (pf *PhaseFlow) HandleMouseClick(msg zeroterm.MouseClickMsg) bool {
	zones := pf.zoneIDs[:min(len(pf.phaseNames), len(pf.zoneIDs))]

	return pf.setSelection(selection.Click(pf.selectedIndex, zones, msg))
}

// Render builds the phase flow and returns the owned content buffer.
// On cache hit returns the existing buffer immediately (zero allocations).
func (pf *PhaseFlow) Render() *buffer.LinesBuf {
	if pf.width == 0 || len(pf.phaseNames) == 0 {
		return pf.content
	}

	if pf.isCacheValid() {
		return pf.content
	}

	pf.ensureZoneIDs()
	pf.content.Reset()

	pf.renderInto(pf.content)

	pf.cacheData = append(pf.cacheData[:0], pf.data...)
	pf.outDirty = false

	return pf.content
}

func (pf *PhaseFlow) RenderInto(dst *buffer.LinesBuf) {
	dst.AppendFrom(pf.Render())
}

func (pf *PhaseFlow) setSelection(idx int) bool {
	if pf.selectedIndex == idx {
		return false
	}

	pf.selectedIndex = idx
	pf.outDirty = true

	return true
}

func (pf *PhaseFlow) ensureZoneIDs() {
	if pf.zonePrefix == "" || len(pf.zoneIDs) == len(pf.phaseNames) {
		return
	}

	pf.zoneIDs = make([]zeroterm.ZoneID, len(pf.phaseNames))
	for idx := range pf.zoneIDs {
		pf.zoneIDs[idx] = zeroterm.NewZoneID()
	}
}

func (pf *PhaseFlow) isCacheValid() bool {
	return !pf.outDirty && slices.Equal(pf.cacheData, pf.data) && !pf.animationNeedsUpdate()
}
