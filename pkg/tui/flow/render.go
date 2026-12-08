package flow

import (
	"math"
	"strconv"
	"time"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

func (pf *PhaseFlow) renderInto(buf *buffer.LinesBuf) {
	numPhases := len(pf.phaseNames)

	arrowWidth := style.CellWidth(pf.styles.PhaseArrow)
	available := pf.width - arrowWidth*(numPhases-1)

	if available <= 0 {
		return
	}

	base := available / numPhases
	extra := available % numPhases

	var colWidths [16]int
	for i := range numPhases {
		colWidths[i] = base
		if i < extra {
			colWidths[i]++
		}
	}

	pf.arrowBuf.Reset()
	pf.styles.Arrow.Width(arrowWidth).Align(style.Center).RenderLineInto(pf.arrowBuf, pf.styles.PhaseArrow)

	for len(pf.cellBufs) < numPhases {
		pf.cellBufs = append(pf.cellBufs, buffer.NewLinesBuf())
	}

	pf.parts = pf.parts[:0]

	for idx := range numPhases {
		phaseData := PhaseData{}
		if idx < len(pf.data) {
			phaseData = pf.data[idx]
		}

		if idx > 0 {
			pf.parts = append(pf.parts, pf.arrowBuf)
		}

		pf.parts = append(pf.parts, pf.buildCellBuf(idx, phaseData, colWidths[idx], idx == pf.selectedIndex))
	}

	style.JoinHorizontalBufs(pf.joinBuf, style.Top, pf.parts...)
	centerLinesInto(buf, pf.joinBuf, pf.width)
}

func (pf *PhaseFlow) buildCellBuf(idx int, data PhaseData, colWidth int, isSelected bool) *buffer.LinesBuf {
	state := determineState(data)
	pillBuf := pf.createAnimatedGradientPill(pf.phaseNames[idx], state)
	pillWidth := style.MaxLineWidth(pillBuf)

	pf.cellBuf.Reset()
	centerLinesInto(pf.cellBuf, pillBuf, pillWidth)

	pf.writeStatusLines(pf.cellBuf, data, pillWidth, isSelected)

	if pf.zonePrefix != "" && idx < len(pf.zoneIDs) {
		pf.zonedBuf.Reset()
		pf.zoneIDs[idx].MarkLines(pf.cellBuf, pf.zonedBuf)
		pf.cellBuf, pf.zonedBuf = pf.zonedBuf, pf.cellBuf
	}

	dst := pf.cellBufs[idx]
	dst.Reset()
	centerLinesInto(dst, pf.cellBuf, colWidth)

	return dst
}

func centerLinesInto(dst *buffer.LinesBuf, src *buffer.LinesBuf, targetWidth int) {
	for i := range src.Len() {
		line := src.Line(i)
		pad := targetWidth - style.CellWidth(line)

		if pad <= 0 {
			dst.WriteLine(line)
		} else {
			l := pad / 2
			dst.WriteLine(style.PaddingBytes(l), line, style.PaddingBytes(pad-l))
		}
	}
}

func (pf *PhaseFlow) renderCount(val int, sty style.Style) {
	if val <= 0 {
		return
	}

	pf.countBytes = strconv.AppendInt(pf.countBytes[:0], int64(val), 10) //nolint:mnd
	sty.RenderLineInto(pf.statusBuf, pf.countBytes)
}

// joinStatusBuf assembles pf.statusBuf lines into pf.statusLine with separators,
// then centers into dst at pillWidth. When selBgStyle is non-zero, it is used
// to render background-colored padding spaces.
func (pf *PhaseFlow) joinStatusBuf(dst *buffer.LinesBuf, sepStyle style.Style, pillWidth int, selBgStyle style.Style) {
	hasBg := len(selBgStyle.RenderLine(nil)) > 0
	length := pf.statusBuf.Len()

	if length == 0 {
		if hasBg && pillWidth > 0 {
			selBgStyle.RenderLineInto(dst, style.PaddingBytes(pillWidth))
		} else {
			dst.WriteLine(nil)
		}

		return
	}

	pf.statusLine.Reset()
	pf.statusLine.EmptyLine()

	var (
		bgSpace []byte
		pad     int
	)

	if hasBg {
		pad = pillWidth - pf.statusWidth(sepStyle)
		if pad > 0 {
			bgSpace = selBgStyle.RenderLine([]byte(" "))
		}
	}

	left := pad / 2
	for range left {
		pf.statusLine.AppendToLine(bgSpace)
	}

	for i := range length {
		if i > 0 {
			sepStyle.RenderAppend(pf.statusLine, slashSep)
		}

		pf.statusLine.AppendToLine(pf.statusBuf.Line(i))
	}

	for range pad - left {
		pf.statusLine.AppendToLine(bgSpace)
	}

	centerLinesInto(dst, pf.statusLine, pillWidth)
}

func (pf *PhaseFlow) statusWidth(sepStyle style.Style) int {
	length := pf.statusBuf.Len()
	width := 0

	if length > 1 {
		width = (length - 1) * (1 + style.CellWidth(sepStyle.RenderLine(slashSep)))
	}

	for i := range length {
		width += style.CellWidth(pf.statusBuf.Line(i))
	}

	return width
}

func (pf *PhaseFlow) writeStatusLines(dst *buffer.LinesBuf, data PhaseData, pillWidth int, isSelected bool) {
	pf.statusBuf.Reset()

	var selBg style.Style

	status, separator := pf.styles.Status, pf.styles.StatusSeparator

	if isSelected {
		status = pf.styles.StatusSel
		separator, selBg = pf.styles.SelBgStyle, pf.styles.SelBgStyle
	}

	pf.renderCount(data.Running, status.Running)
	pf.renderCount(data.Failed, status.Failed)
	pf.renderCount(data.Done, status.Done)
	pf.joinStatusBuf(dst, separator, pillWidth, selBg)
}

func (pf *PhaseFlow) createAnimatedGradientPill(text []byte, state PhaseState) *buffer.LinesBuf {
	now := time.Now()
	lastTime := pf.animation.lastTime.Load()

	if lastTime.IsZero() || now.Sub(lastTime) >= animInterval {
		pf.animation.lastTime.Store(now)

		t := float64(now.UnixNano()%int64(gradientCycleTime)) / float64(gradientCycleTime)
		progress := math.Sin(t*2*math.Pi)*animAmplitude + animAmplitude
		pf.animation.progress.Store(math.Float64bits(progress))
	}

	progress := math.Float64frombits(pf.animation.progress.Load())
	gradient := pf.styles.gradientForState(state)

	finalColor := gradient.Dark.BlendLuv(gradient.Light, progress)
	hexColor := style.Color(finalColor.Hex())

	pf.pillBuf.Reset()
	pf.styles.Pill.Background(hexColor).RenderLineInto(pf.pillBuf, text)

	return pf.pillBuf
}

func (pf *PhaseFlow) animationNeedsUpdate() bool {
	lastTime := pf.animation.lastTime.Load()

	return lastTime.IsZero() || time.Since(lastTime) >= animInterval
}

func determineState(data PhaseData) PhaseState {
	if data.Running > 0 {
		return StateRunning
	}

	if data.Failed > 0 {
		return StateFailed
	}

	if data.Done > 0 {
		return StateDone
	}

	return Idle
}
