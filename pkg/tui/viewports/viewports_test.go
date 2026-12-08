package viewports

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/zeroterm"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

func splitLines(s string) *buffer.LinesBuf {
	lb := buffer.NewLinesBuf()
	if s != "" {
		lb.WriteLines(bytes.Split([]byte(s), []byte("\n")))
	}

	return lb
}

func newTestViewports() *Viewports {
	return New(&Dimensions{Width: 100, Height: 50}, 10, style.Style{}, style.Style{}, style.Style{})
}

func newColoredBorderViewports() *Viewports {
	border := style.NewStyle().Foreground(style.Color("1"))

	return New(&Dimensions{Width: 100, Height: 50}, 10, border, style.Style{}, style.Style{})
}

func assertViewportContent(t *testing.T, viewports *Viewports, path xpath.Xpath, want string) {
	t.Helper()

	content := viewports.GetViewportContent(path)
	require.NotNil(t, content, "content for %s", path.String())
	assert.Equal(t, want, string(content.Line(0)), "first line of %s", path.String())
}

func debugText(viewports *Viewports) string {
	buf := buffer.NewLinesBuf()
	viewports.Debug(buf)

	return buffer.LinesBufToStringForTests(buf)
}

func TestNew(t *testing.T) {
	t.Parallel()

	border := style.NewStyle().Foreground(style.Color("1"))
	highlight := style.NewStyle().Background(style.Color("2"))
	highlightBorder := style.NewStyle().Background(style.Color("3"))
	viewports := New(&Dimensions{Width: 100, Height: 50}, 10, border, highlight, highlightBorder)

	assert.Equal(t, &Dimensions{Width: 100, Height: 50}, viewports.dimensions)
	assert.Equal(t, "main", viewports.mainXpath.String())
	assert.Equal(t, viewports.mainXpath, viewports.activeXpath, "activeXpath should be mainXpath initially")
	assert.False(t, viewports.IsFullscreen())
}

func TestContentWidth(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 98, newTestViewports().ContentWidth())
}

func TestFullscreen(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")
	viewports.SetFullscreen(path)
	assert.True(t, viewports.IsFullscreen())
	assert.Equal(t, path, viewports.GetFullscreenXpath())

	viewports.ExitFullscreen()
	assert.False(t, viewports.IsFullscreen())
}

func TestActiveInnerViewport(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	assert.False(t, viewports.HasActiveInner(), "main is initially active")
	assert.Empty(t, viewports.GetActiveInnerViewportXpath().String())

	_, ok := viewports.GetActiveInnerViewportContent()
	assert.False(t, ok, "main is not an inner viewport")

	path := xpath.New("test", "item")
	viewports.activeXpath = path
	assert.True(t, viewports.HasActiveInner(), "a non-main path can be active before render")
	assert.Equal(t, path, viewports.GetActiveInnerViewportXpath())

	viewports.DeselectAll()
	assert.False(t, viewports.HasActiveInner(), "deselect returns to main")

	viewports.RenderViewportVersioned(path, splitLines("test content"), 1, 0)
	viewports.activeXpath = path
	content, ok := viewports.GetActiveInnerViewportContent()
	require.True(t, ok, "active inner viewport must expose its content")
	require.NotEmpty(t, content)
	assert.Equal(t, "test content", string(content[0]))
}

func TestGetViewportContent(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")
	viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)
	assertViewportContent(t, viewports, path, "content")
	assert.Nil(t, viewports.GetViewportContent(xpath.New("missing")))
}

func TestReset(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	first, second := xpath.New("test", "item1"), xpath.New("test", "item2")
	viewports.RenderViewportVersioned(first, splitLines("content1"), 1, 0)
	viewports.RenderViewportVersioned(second, splitLines("content2"), 1, 0)
	viewports.SetFullscreen(first)
	viewports.activeXpath = second
	viewports.Reset()

	assert.False(t, viewports.IsFullscreen())
	assert.Equal(t, viewports.mainXpath, viewports.activeXpath)
	assert.Nil(t, viewports.GetViewportContent(first))
	assert.Nil(t, viewports.GetViewportContent(second))
}

func TestRemoveIfExistsViewport(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")
	viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)
	viewports.activeXpath = path
	viewports.RemoveIfExistsViewport(path)

	assert.Nil(t, viewports.GetViewportContent(path))
	assert.Equal(t, viewports.mainXpath, viewports.activeXpath, "removing the active viewport must return to main")
}

func TestGetOrCreateViewportVersioned(t *testing.T) {
	t.Parallel()

	const content = "line1\nline2\nline3"

	viewports := newColoredBorderViewports()
	path := xpath.New("test", "item")
	first := buffer.LinesBufToStringForTests(viewports.RenderViewportVersioned(path, splitLines(content), 1, 0))
	assert.True(t, strings.Contains(first, "╭") || strings.Contains(first, "│"), "versioned viewport must have a border")

	second := buffer.LinesBufToStringForTests(viewports.RenderViewportVersioned(path, splitLines(content), 1, 0))
	assert.Equal(t, first, second, "cached output should match")
}

func TestGetOrCreateLabelViewport(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	result := viewports.RenderLabelViewport(xpath.New("test", "label"), splitLines("label text"), 1, 0)
	output := buffer.LinesBufToStringForTests(result)

	assert.False(t, strings.Contains(output, "╭") || strings.Contains(output, "│"), "label viewport has no border")
	assert.Contains(t, output, "\x1b[", "ANSI zone marker")
}

func TestGetOrCreateMainViewport(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	content := strings.Repeat("line\n", 100)
	result := viewports.RenderMainViewport(splitLines(content), 1, 5)
	output := buffer.LinesBufToStringForTests(result)

	assert.Equal(t, 5, result.Len(), "fixed-height main viewport")
	assert.True(t, strings.Contains(output, "█") || strings.Contains(output, "░"), "overflow needs a scrollbar")
	assert.Contains(t, output, "\x1b[", "ANSI zone marker")
}

func TestRenderFullscreenViewport_AlwaysBordered(t *testing.T) {
	t.Parallel()

	viewports := newColoredBorderViewports()
	path := xpath.New("test", "fullscreen")
	content := strings.Repeat("line\n", 100)
	result := viewports.RenderFullscreenViewport(path, splitLines(content), 1, 5)
	output := buffer.LinesBufToStringForTests(result)

	assert.True(t, strings.Contains(output, "╭") || strings.Contains(output, "╮"), "top corners")
	assert.True(t, strings.Contains(output, "╰") || strings.Contains(output, "╯"), "bottom corners")
	assert.Contains(t, output, "│", "vertical border")
	assert.True(t, strings.Contains(output, "█") || strings.Contains(output, "░"), "overflow needs a scrollbar")
	assert.Len(t, strings.Split(strings.TrimSuffix(output, "\n"), "\n"), 45, "fullscreen height")
}

func TestFullscreenLabel_EnablesBorder(t *testing.T) {
	t.Parallel()

	viewports := newColoredBorderViewports()
	path := xpath.New("test", "label")
	labelOutput := buffer.LinesBufToStringForTests(viewports.RenderLabelViewport(path, splitLines("label content"), 1, 0))
	assert.NotContains(t, labelOutput, "╭", "label viewport should not have border")

	result := viewports.RenderFullscreenViewport(path, splitLines("label content"), 2, 5)
	output := buffer.LinesBufToStringForTests(result)

	for _, glyph := range []string{"╭", "╮", "╰", "╯", "│"} {
		assert.Contains(t, output, glyph, "fullscreen label border")
	}
}

func TestFullscreenLabel_UsesGetViewportContent(t *testing.T) {
	t.Parallel()

	viewports := newColoredBorderViewports()
	path := xpath.New("test", "label")
	viewports.RenderLabelViewport(path, splitLines("label content"), 0, 0)
	content := viewports.GetViewportContent(path)
	require.NotNil(t, content)
	assert.Equal(t, "label content", string(content.Line(0)))

	// Replacing the label with a fullscreen item must keep its original buffer.
	result := viewports.RenderFullscreenViewport(path, content, 0, 5)
	output := buffer.LinesBufToStringForTests(result)
	assert.Contains(t, output, "label content", "same-version fullscreen render")
	assert.Contains(t, output, "╭", "fullscreen label border")
	assert.Same(t, content, viewports.GetViewportContent(path))
}

func TestRenderFullscreenViewport_FullWidth(t *testing.T) {
	t.Parallel()

	viewports := New(&Dimensions{Width: 80, Height: 50}, 10, style.Style{}, style.Style{}, style.Style{})
	path := xpath.New("test", "fullscreen")
	result := viewports.RenderFullscreenViewport(path, splitLines(strings.Repeat("x", 200)), 1, 0)
	require.NotEmpty(t, result.Lines())
	assert.Contains(t, string(result.Line(0)), "╭", "first line must be the top border")
	assert.Equal(t, 80, requireViewportItem(t, viewports, path).model.Width(), "fullscreen width")
	assert.Contains(t, debugText(viewports), "80x")
}

func TestVersionTracking(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")

	for _, step := range []struct {
		content string
		version uint64
	}{
		{"content v1", 1},
		{"content v1 updated", 1},
		{"content v2", 2},
	} {
		viewports.RenderViewportVersioned(path, splitLines(step.content), step.version, 0)
		assertViewportContent(t, viewports, path, step.content)
	}
}

func TestActiveHighlighting(t *testing.T) {
	t.Parallel()

	highlight := style.NewStyle().Background(style.Color("1"))
	highlightBorder := style.NewStyle().Background(style.Color("2"))
	viewports := New(&Dimensions{Width: 100, Height: 50}, 10, style.Style{}, highlight, highlightBorder)
	path := xpath.New("test", "item")
	viewports.activeXpath = path
	result := viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)
	assert.Contains(t, buffer.LinesBufToStringForTests(result), "\x1b[", "active viewport ANSI styling")
}

func TestRenderViewportContentEdges(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, content string
		indent        int
	}{
		{"indented", "content", 10},
		{"empty", "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			viewports := newTestViewports()
			result := viewports.RenderViewportVersioned(xpath.New("test", tt.name), splitLines(tt.content), 1, tt.indent)
			assert.NotEmpty(t, buffer.LinesBufToStringForTests(result))
		})
	}
}

func TestRenderViewportAtMinimumDimensions(t *testing.T) {
	t.Parallel()

	viewports := New(&Dimensions{Width: 1, Height: 1}, 10, style.Style{}, style.Style{}, style.Style{})
	result := viewports.RenderViewportVersioned(xpath.New("test", "item"), splitLines("content"), 1, 0)
	assert.NotEmpty(t, buffer.LinesBufToStringForTests(result))
}

func TestUpdate_MouseClick(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")
	viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)
	result := viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)

	frame := buffer.NewLinesBufDiff()
	frame.WriteLines(result.Lines())

	click := zeroterm.MouseClickMsg{
		X:      5,
		Y:      0,
		Button: zeroterm.MouseLeft,
		Lines:  frame,
	}
	assert.Nil(t, viewports.Update(click))
	assert.Equal(t, path, viewports.GetActiveInnerViewportXpath(), "click must select the rendered zone")
}

func TestUpdate_NilViewports(t *testing.T) {
	t.Parallel()

	var viewports *Viewports

	assert.Nil(t, viewports.Update(zeroterm.KeyPressMsg{}))
}

func TestDebug(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := xpath.New("test", "item")
	viewports.RenderViewportVersioned(path, splitLines("content"), 1, 0)

	debug := debugText(viewports)
	assert.Contains(t, debug, "Viewports: 1")
	assert.Contains(t, debug, "100x50")
	assert.Contains(t, debug, path.String())
}

func TestMultipleViewports(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()

	suffixes := []string{"1", "2", "3"}
	for _, suffix := range suffixes {
		viewports.RenderViewportVersioned(xpath.New("test", "item"+suffix), splitLines("content"+suffix), 1, 0)
	}

	for _, suffix := range suffixes {
		assertViewportContent(t, viewports, xpath.New("test", "item"+suffix), "content"+suffix)
	}

	assert.Contains(t, debugText(viewports), "Viewports: 3")
}

// fireShrinkTick delivers the tick the scheduler currently has armed.
func fireShrinkTick(viewports *Viewports) {
	viewports.Update(shrinkTickMsg{generation: viewports.shrinkTickGeneration})
}

func timedShrinkTestViewports() (*Viewports, func(time.Duration)) {
	viewports := newTestViewports()
	now := time.Unix(1_700_000_000, 0)
	viewports.now = func() time.Time { return now }

	return viewports, func(delta time.Duration) { now = now.Add(delta) }
}

func seedPendingShrink(viewports *Viewports, name string) xpath.Xpath {
	path := xpath.New("test", name)
	viewports.RenderViewportVersioned(path, splitLines("one\ntwo\nthree"), 1, 0)
	viewports.RenderViewportVersioned(path, splitLines("one"), 2, 0)

	return path
}

func requireViewportItem(t *testing.T, viewports *Viewports, path xpath.Xpath) *item {
	t.Helper()

	itm, ok := viewports.items.Get(path)
	require.True(t, ok, "viewport %s must exist", path.String())

	return itm
}

func TestAutoHeightShrinkDeferredUntilGracePeriod(t *testing.T) {
	t.Parallel()

	viewports, advance := timedShrinkTestViewports()
	path := xpath.New("test", "output")
	viewports.RenderViewportVersioned(path, splitLines("one\ntwo\nthree"), 1, 0)
	itm := requireViewportItem(t, viewports, path)
	require.Equal(t, 5, itm.model.Height(), "3 content lines + border")

	viewports.RenderViewportVersioned(path, splitLines("one"), 2, 0)
	assert.Equal(t, 5, itm.model.Height(), "transient shrink must keep the height")
	require.True(t, itm.model.PendingShrink(), "smaller content must be pending a shrink")
	assert.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}), "pending shrink must arm a tick")
	assert.Nil(t, viewports.Update(zeroterm.PostRenderMsg{}), "the tick must not be armed twice")

	advance(autoShrinkDelay / 2)
	fireShrinkTick(viewports)
	assert.Equal(t, 5, itm.model.Height(), "height must hold before the grace period ends")
	assert.False(t, viewports.ConsumeDirty(), "holding the height must not invalidate renders")

	advance(autoShrinkDelay)
	fireShrinkTick(viewports)
	assert.True(t, viewports.ConsumeDirty(), "releasing a shrink must invalidate cached renders")

	viewports.RenderViewportVersioned(path, splitLines("one"), 2, 0)
	assert.Equal(t, 3, itm.model.Height(), "viewport must shrink after the grace period")
	assert.False(t, itm.model.PendingShrink(), "released height must no longer be pending")
}

func TestAutoHeightShrinkCancelledWhenContentGrowsBack(t *testing.T) {
	t.Parallel()

	viewports, advance := timedShrinkTestViewports()
	path := seedPendingShrink(viewports, "output")
	itm := requireViewportItem(t, viewports, path)
	require.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}))

	advance(autoShrinkDelay / 2)
	viewports.RenderViewportVersioned(path, splitLines("one\ntwo\nthree"), 3, 0)
	require.False(t, itm.model.PendingShrink(), "growing back must cancel the pending shrink")

	advance(autoShrinkDelay)
	fireShrinkTick(viewports)
	assert.Equal(t, 5, itm.model.Height(), "cancelled shrink must not resize the viewport")
	assert.False(t, viewports.ConsumeDirty(), "cancelled shrink must not invalidate renders")
}

func TestAllowShrinkReleasesHeightImmediately(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	path := seedPendingShrink(viewports, "output")
	viewports.AllowShrink(path)
	viewports.RenderViewportVersioned(path, splitLines("one"), 2, 0)
	itm := requireViewportItem(t, viewports, path)
	assert.Equal(t, 3, itm.model.Height(), "AllowShrink must resize on the next render")
}

func TestAllowShrinkMissingViewportIsNoop(t *testing.T) {
	t.Parallel()

	newTestViewports().AllowShrink(xpath.New("missing"))
}

func TestAutoHeightShrinkDeadlineAfterUpdate(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, content          string
		version                uint64
		updateAfter            time.Duration
		holdsAtInitialDeadline bool
	}{
		{
			name:                   "new version restarts grace period",
			content:                "uno",
			version:                3,
			updateAfter:            autoShrinkDelay / 2,
			holdsAtInitialDeadline: true,
		},
		{
			name:        "same version snapshot keeps original deadline",
			content:     "one",
			version:     2,
			updateAfter: autoShrinkDelay - 100*time.Millisecond,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			viewports, advance := timedShrinkTestViewports()
			path := seedPendingShrink(viewports, "output")
			itm := requireViewportItem(t, viewports, path)
			require.True(t, itm.model.PendingShrink())

			advance(tt.updateAfter)
			viewports.RenderViewportVersioned(path, splitLines(tt.content), tt.version, 0)
			advance(autoShrinkDelay - tt.updateAfter)
			fireShrinkTick(viewports)

			if tt.holdsAtInitialDeadline {
				assert.Equal(t, 5, itm.model.Height(), "recent output activity must extend the hold")
				assert.False(t, viewports.ConsumeDirty(), "extended hold must not invalidate renders")

				advance(autoShrinkDelay)
				fireShrinkTick(viewports)
			}

			assert.True(t, viewports.ConsumeDirty(), "the due tick must release the hold")
			viewports.RenderViewportVersioned(path, splitLines(tt.content), tt.version, 0)
			assert.Equal(t, 3, itm.model.Height(), "viewport must shrink on the next render")
		})
	}
}

func TestStaleShrinkTickKeepsArmedTimer(t *testing.T) {
	t.Parallel()

	viewports, advance := timedShrinkTestViewports()
	path := seedPendingShrink(viewports, "output")
	require.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}), "a tick must be armed")

	viewports.Update(shrinkTickMsg{generation: viewports.shrinkTickGeneration - 1})
	assert.False(t, viewports.shrinkTickAt.IsZero(), "a stale tick must not clear the armed timer")

	advance(autoShrinkDelay)
	fireShrinkTick(viewports)
	itm := requireViewportItem(t, viewports, path)
	viewports.RenderViewportVersioned(path, splitLines("one"), 2, 0)
	assert.Equal(t, 3, itm.model.Height(), "the armed tick must still release the hold")
}

func TestShrinkTickReleasesOnlyDueViewports(t *testing.T) {
	t.Parallel()

	viewports, advance := timedShrinkTestViewports()
	start := viewports.now()
	firstPath := seedPendingShrink(viewports, "first")

	advance(autoShrinkDelay / 2)

	secondPath := seedPendingShrink(viewports, "second")

	require.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}), "the earliest deadline must arm a tick")
	assert.WithinDuration(t, start.Add(autoShrinkDelay), viewports.shrinkTickAt, time.Millisecond)

	advance(autoShrinkDelay / 2)
	fireShrinkTick(viewports)
	first := requireViewportItem(t, viewports, firstPath)
	second := requireViewportItem(t, viewports, secondPath)
	viewports.RenderViewportVersioned(firstPath, splitLines("one"), 2, 0)
	viewports.RenderViewportVersioned(secondPath, splitLines("one"), 2, 0)

	assert.Equal(t, 3, first.model.Height(), "the first viewport must shrink at its deadline")
	assert.Equal(t, 5, second.model.Height(), "the second viewport must keep its hold until its own deadline")
	require.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}), "the remaining deadline must arm a new tick")

	advance(autoShrinkDelay / 2)
	fireShrinkTick(viewports)
	viewports.RenderViewportVersioned(secondPath, splitLines("one"), 2, 0)
	assert.Equal(t, 3, second.model.Height(), "the second viewport must shrink at its own deadline")
}

func TestResetClearsPendingShrinkState(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()
	seedPendingShrink(viewports, "output")
	require.True(t, viewports.hasPendingShrink)
	require.NotNil(t, viewports.Update(zeroterm.PostRenderMsg{}))

	generation := viewports.shrinkTickGeneration
	viewports.dirty = true
	viewports.Reset()

	assert.False(t, viewports.dirty, "reset must not leave a stale dirty flag")
	assert.False(t, viewports.hasPendingShrink, "reset must drop pending holds")
	assert.True(t, viewports.shrinkTickAt.IsZero(), "reset must disarm the tick")
	assert.Greater(t, viewports.shrinkTickGeneration, generation, "reset must invalidate in-flight ticks")
	assert.Equal(t, viewports.mainXpath, viewports.lastActiveXpath)
	assert.Zero(t, viewports.lastActiveYOffset)
}

func TestMainAutoHeightFollowsContentWithoutHold(t *testing.T) {
	t.Parallel()

	viewports := newTestViewports()

	// Both zero and negative explicit heights mean auto-size, on one live item.
	for _, tt := range []struct {
		height  int
		version uint64
	}{{0, 1}, {-2, 3}} {
		tall := viewports.RenderMainViewport(splitLines("one\ntwo\nthree"), tt.version, tt.height)
		require.Equal(t, 3, tall.Len(), "grow with height argument %d", tt.height)

		short := viewports.RenderMainViewport(splitLines("one"), tt.version+1, tt.height)
		assert.Equal(t, 1, short.Len(), "shrink immediately with height argument %d", tt.height)
	}
}
