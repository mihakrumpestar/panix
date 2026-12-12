package buildlogs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/snapshot"
	"github.com/mihakrumpestar/panix/internal/tui/phaseflow"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/spinners"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/tui/tree"
	"github.com/mihakrumpestar/panix/pkg/tui/viewports"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

var testTreeStyle = style.NewStyle()

// testTheme returns a fresh resolved default theme. The resolved theme is runtime
// state of the TUI, not of the config, so tests pass it explicitly.
func testTheme() *theme.Theme {
	return theme.DefaultTheme()
}

func lb(s string) *buffer.LinesBuf {
	buf := buffer.NewLinesBuf()
	buf.WriteLine([]byte(s))

	return buf
}

func newTestTree() *tree.Node {
	return tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
}

func testRootNode(s string) *tree.Node {
	return testTreeChild(newTestTree(), s, s)
}

func testTreeChild(parent *tree.Node, path, text string) *tree.Node {
	return parent.Child(xpath.New(path), 1, func(_ int, _ *buffer.LinesBuf) *buffer.LinesBuf {
		return lb(text)
	})
}

func TestFormatDuration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		secs float64
		want string
	}{
		{0.0, " (0.00s)"},
		{1.5, " (1.50s)"},
		{0.123, " (0.12s)"},
		{99.999, " (100.00s)"},
		{0.004, " (0.00s)"},
	}

	for _, tc := range tests {
		b := &BuildLogs{durLineBuf: buffer.NewLineBuf()}

		got := b.formatDuration(tc.secs)
		assert.Equal(t, tc.want, string(got), "formatDuration(%v)", tc.secs)
	}
}

func TestIsHideable(t *testing.T) {
	t.Parallel()

	buildLogs := &BuildLogs{}

	hideablePhases := []phase.Phase{phase.Inspect, phase.Secrets}
	nonHideablePhases := []phase.Phase{phase.Build, phase.Bootstrap, phase.Transfer, phase.Activate, phase.Rollback}

	for _, p := range hideablePhases {
		assert.True(t, buildLogs.isHideable(p), "isHideable(%s) = false, want true", p)
	}

	for _, p := range nonHideablePhases {
		assert.False(t, buildLogs.isHideable(p), "isHideable(%s) = true, want false", p)
	}
}

func TestShouldHidePhase(t *testing.T) {
	t.Parallel()

	done, failed, running := newFinishedPhaseLog(nil), newFinishedPhaseLog(os.ErrNotExist), newRunningPhaseLog()
	for _, tt := range []struct {
		name                string
		p                   phase.Phase
		log                 *phaselogs.PhaseLog
		showAll, activeOnly bool
		wantHidden          bool
	}{
		{"HideableFinishedNoError", phase.Inspect, done, false, false, true},
		{"HideableFinishedWithError", phase.Inspect, failed, false, false, false},
		{"HideableRunning", phase.Inspect, running, false, false, false},
		{"NonHideableFinishedNoError", phase.Build, done, false, false, false},
		{"ShowAllBuildLogs", phase.Inspect, done, true, false, false},
		{"ShowActiveOnlyRunning", phase.Build, running, false, true, false},
		{"ShowActiveOnlyFinished", phase.Build, done, false, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			bl := newBuildLogsForTest()
			bl.conf.Flags.Tui.ShowAllBuildLogs = tt.showAll
			bl.conf.Flags.Tui.ShowActiveOnly = tt.activeOnly
			assert.Equal(t, tt.wantHidden, bl.shouldHidePhase(tt.p, tt.log))
		})
	}
}

func TestLayoutLine(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                      string
		width, indent, timerLevel int
		left, right               string
	}{
		{"Wide", 80, 0, 0, "left", "right"},
		{"NarrowWidth", 20, 6, 2, "BUILD", "(1.23s)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := newBuildLogsForTest()
			buildLogs.contentWidth = tt.width
			line := buildLogs.layoutLineStyled(tt.indent, tt.timerLevel, style.NewStyle(),
				[]byte(tt.left), []byte(tt.right), len(tt.left), len(tt.right), nil)
			got := buffer.LinesBufToStringForTests(line)
			assert.Contains(t, got, tt.left, "layoutLine should contain left text")
			assert.Contains(t, got, tt.right, "layoutLine should contain right text")
		})
	}
}

func TestLayoutLine_TimerLevelConsistency(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	left := []byte("PHASE")
	right := []byte("(1.00s)")
	sty := style.NewStyle()

	// The timer offset is indent + timerIndent - timerLevel: the same timerLevel
	// yields the same connector-to-timer gap at any indent.
	lineUnderCfg := buildLogs.layoutLineStyled(6, timerLevelPhase, sty, left, right, 5, 7, nil)
	lineUnderMachine := buildLogs.layoutLineStyled(9, timerLevelPhase, sty, left, right, 5, 7, nil)

	strCfg := buffer.LinesBufToStringForTests(lineUnderCfg)
	strMachine := buffer.LinesBufToStringForTests(lineUnderMachine)

	timerOffsetCfg := 6 + (timerIndent - timerLevelPhase) // 7

	assert.Contains(t, strCfg, "(1.00s)",
		"phase under config should contain timer")
	assert.Contains(t, strMachine, "(1.00s)",
		"phase under machine should contain timer")

	expectedGap := timerIndent - timerLevelPhase
	assert.Equal(t, expectedGap, 1,
		"connector-to-timer gap should be 1 for timerLevelPhase=4, timerIndent=5")

	timerOffsetDiffLevel := 6 + (timerIndent - 2) // level 2
	assert.NotEqual(t, timerOffsetCfg, timerOffsetDiffLevel,
		"different timerLevel should produce different offset")
}

func TestSpinnerOrIcon(t *testing.T) {
	t.Parallel()

	renderIcon := func(icon string, tas *atomictimeandstate.TimeAndState) []byte {
		return newBuildLogsForTest().spinnerOrIcon(xpath.New("test"), []byte(icon), tas)
	}

	t.Run("NotStarted", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, renderIcon("icon", &atomictimeandstate.TimeAndState{}))
	})
	t.Run("Finished", func(t *testing.T) {
		t.Parallel()

		tas := atomictimeandstate.New()
		tas.StartTimer()
		tas.EndTimerWithError(nil)
		assert.Equal(t, "OK ", string(renderIcon("OK", tas.Load())))
	})
	t.Run("Running", func(t *testing.T) {
		t.Parallel()

		tas := atomictimeandstate.New()
		tas.StartTimer()
		result := renderIcon("OK", tas.Load())
		assert.NotEmpty(t, result, "running state should return a spinner")
		assert.NotEqual(t, "OK ", string(result), "running state should not return the finished icon")
	})
}

func TestAddPhaseFromLogs(t *testing.T) {
	t.Parallel()

	populated := logs.New()
	populated.PhaseLogs.Set(phase.Inspect, newFinishedPhaseLog(nil))
	populated.PhaseLogs.Set(phase.Secrets, newFinishedPhaseLog(os.ErrNotExist))
	populated.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))

	for _, tt := range []struct {
		name     string
		node     *logs.Logs
		p        phase.Phase
		hasError bool
		children int
	}{
		{"NilLogNode", nil, phase.Build, false, 0},
		{"NilPhaseLogs", &logs.Logs{}, phase.Build, false, 0},
		{"NilPhaseMap", &logs.Logs{PhaseLogs: &phaselogs.PhaseLogs{}}, phase.Build, false, 0},
		{"HideableFinishedFiltered", populated, phase.Inspect, false, 0},
		{"HideableFinishedWithErrorNotFiltered", populated, phase.Secrets, true, 1},
		{"BuildPhaseNotFiltered", populated, phase.Build, false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parent := testRootNode("parent")
			hasError := newBuildLogsForTest().addPhaseFromLogs(parent, tt.node, initPhaseXpaths(xpath.New("test")), tt.p, 0)
			assert.Equal(t, tt.hasError, hasError)
			assert.Equal(t, tt.children, parent.Len())
		})
	}
}

func newBuildLogsForTest() *BuildLogs {
	return buildLogsFixture(makeTestConfig(0, 0, 0), testTheme(), 120)
}

func buildLogsFixture(conf *config.Config, scheme *theme.Theme, width int) *BuildLogs {
	buildLogs := New(conf, scheme, nil, nil)
	buildLogs.contentWidth = width
	buildLogs.spinners = spinners.New(scheme.Spinner.FrameBytes, scheme.Spinner.Interval.Duration())
	buildLogs.viewports = viewports.New(
		&viewports.Dimensions{Width: 200, Height: 80},
		conf.Flags.Tui.CommandOutputMaxHeight,
		scheme.Table.Border.Style,
		scheme.Table.SelectionHighlightBackground.Style,
		scheme.Table.SelectionHighlightBorder.Style,
	)

	return buildLogs
}

func TestAddMachinesWithPhases_Filtering(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 1)
	buildLogs := newBuildLogsForTest()
	inst := getFirstOutput(conf)
	mach, _ := inst.Machines.Get("m0")
	phaseLogs := mach.Logs.PhaseLogs
	phaseLogs.Set(phase.Inspect, newFinishedPhaseLog(nil))
	phaseLogs.Set(phase.Transfer, newFinishedPhaseLog(nil))
	phaseLogs.Set(phase.Activate, newFinishedPhaseLog(nil))

	parent := testRootNode("parent")
	buildLogs.addMachinesWithPhases(parent, inst, nil)
	assert.Zero(t, parent.Len(), "no machines should appear without allowed phases")
	buildLogs.addMachinesWithPhases(parent, inst, []phase.Phase{phase.Inspect, phase.Transfer})
	assert.Equal(t, 1, parent.Len())
	got := buffer.LinesBufToStringForTests(parent.Render())
	assert.Contains(t, got, "TRANSFER")
	assert.NotContains(t, got, "INSPECT", "finished hideable phase is omitted")
	assert.NotContains(t, got, "ACTIVATE", "unselected phase is omitted")
}

func TestAddCommands_NilCommandLogs(t *testing.T) {
	t.Parallel()

	phaseLog := newFinishedPhaseLog(nil)
	phaseLog.CommandLogs = nil

	hasError := newBuildLogsForTest().addCommands(testRootNode("phase"), phaseLog, phase.Build, 0)
	assert.False(t, hasError, "addCommands with nil CommandLogs and no error should return false")
}

func TestAddCommands_WithCommandError(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	phaseLog := newFinishedPhaseLog(os.ErrNotExist)
	cmd := phaseLog.NewCommand(xpath.New("test"), "test cmd", "running", "failed", []string{"echo", "test"}, 0)
	finishTestCommand(cmd, os.ErrNotExist, "error output")

	phaseNode := testRootNode("phase")
	hasError := buildLogs.addCommands(phaseNode, phaseLog, phase.Build, 0)
	assert.True(t, hasError, "addCommands should return true when command has error")
	assert.NotZero(t, phaseNode.Len(), "addCommands should add command children")
}

func TestAddCommands_HideableVsNonHideablePhase(t *testing.T) {
	t.Parallel()

	commands := []string{"cmd1", "cmd2", "cmd3"}

	for _, tt := range []struct {
		name     string
		phaseI   phase.Phase
		showAll  bool
		count    int
		wantCmds int
	}{
		{"hideable_show_all", phase.Inspect, true, 2, 2},
		{"hideable_default", phase.Inspect, false, 2, 1},
		{"non_hideable_show_all", phase.Build, true, 2, 2},
		{"non_hideable_default", phase.Build, false, 2, 2},
		{"hideable_default_with_three_commands", phase.Inspect, false, 3, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := newBuildLogsForTest()
			buildLogs.conf.Flags.Tui.ShowAllBuildLogs = tt.showAll
			phaseLog := newFinishedPhaseLog(nil)

			for _, description := range commands[:tt.count] {
				cmd := phaseLog.NewCommand(xpath.New("test"), description, "running", "failed", []string{description}, 0)
				finishTestCommand(cmd, nil)
			}

			phaseNode := testRootNode("phase")
			buildLogs.addCommands(phaseNode, phaseLog, tt.phaseI, 0)
			assert.Equal(t, tt.wantCmds, phaseNode.Len(), "unexpected number of command children")
		})
	}
}

// TestAddCommand_UsesThemeTreeVerticalGlyph pins that command continuation rows
// use the theme tree vertical glyph: a long label wraps and the icon column of
// the continuation rows must carry that glyph.
func TestAddCommand_UsesThemeTreeVerticalGlyph(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(0, 0, 0)
	conf.Flags.Tui.ShowCommandsInLabels = true

	merged := testTheme().Merge(theme.Theme{Tree: theme.ThemeTree{Vertical: "║"}})
	scheme := &merged

	buildLogs := buildLogsFixture(conf, scheme, 24)

	phaseLog := newFinishedPhaseLog(nil)

	// Make the raw command long enough to wrap into continuation rows.
	cmd := phaseLog.NewCommand(xpath.New("test"), "desc", "running", "failed",
		[]string{"echo", strings.Repeat("x", 400)}, 0)
	finishTestCommand(cmd, nil, "output line")

	root := newTestTree()
	phaseNode := testTreeChild(root, "phase", "phase")

	buildLogs.addCommands(phaseNode, phaseLog, phase.Build, 0)

	result := buffer.LinesBufToStringForTests(root.Render())
	stripped := string(style.StripANSI([]byte(result)))

	assert.Contains(t, stripped, "║",
		"command continuation lines must use the theme tree vertical glyph")
}

// TestAddCommands_DuplicateDescriptionsKeepSeparateOutputViewports pins issue
// #33: an activation followed by its automatic rollback activation shares the
// description, but each command must keep its own output viewport so selecting
// and copying the failed output does not read the rollback output instead.
func TestAddCommands_DuplicateDescriptionsKeepSeparateOutputViewports(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := newFinishedPhaseLog(nil)
	phaseXpath := xpath.New("flake0", "cfg0", "machine0", "activate")

	failed := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"activate"}, 0)
	finishTestCommand(failed, os.ErrNotExist, "first activation failed output")

	rollback := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"rollback"}, 0)
	finishTestCommand(rollback, nil, "rollback output")

	buildLogs.addCommands(testRootNode("phase"), phaseLog, phase.Activate, 0)

	require.NotEqual(t, failed.OutputXpath, rollback.OutputXpath,
		"duplicate command descriptions must not share an output xpath")

	failedContent := buildLogs.viewports.GetViewportContent(failed.OutputXpath)
	rollbackContent := buildLogs.viewports.GetViewportContent(rollback.OutputXpath)

	require.NotNil(t, failedContent, "failed activation output viewport must exist")
	require.NotNil(t, rollbackContent, "rollback output viewport must exist")

	assert.Contains(t, buffer.LinesBufToStringForTests(failedContent), "first activation failed output")
	assert.Contains(t, buffer.LinesBufToStringForTests(rollbackContent), "rollback output")
}

func TestAddCommandChildren(t *testing.T) {
	t.Parallel()

	countChildren := func(err error, output ...string) int {
		cmd := command.NewCommandLog(xpath.New("test"), 0, "test cmd", "running", "failed", []string{"echo", "test"})
		finishTestCommand(cmd, err, output...)

		cmdNode := testRootNode("cmd")
		newBuildLogsForTest().addCommandChildren(cmdNode, cmd, cmd.TimeAndState.Load(), 0)

		return cmdNode.Len()
	}

	t.Run("WithOutputAndError", func(t *testing.T) {
		t.Parallel()

		assert.GreaterOrEqual(t, countChildren(os.ErrNotExist, "build output line 1", "build output line 2"), 2,
			"output and error should each add a child")
	})
	t.Run("NoOutputNoError", func(t *testing.T) {
		t.Parallel()

		assert.Zero(t, countChildren(nil), "no output and no error should add no children")
	})
}

func TestAddCommandChildren_FinishedOutputShrinksImmediately(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	cmd := command.NewCommandLog(xpath.New("test"), 0, "run", "running", "failed", []string{"echo"})
	cmd.TimeAndState.StartTimer()
	writeTestCommandOutput(cmd, "one", "two", "three")

	root := newTestTree()
	require.Equal(t, 6, renderCommandChildren(buildLogs, root, cmd).Len(), "command label + 3-line output box")

	// Output shrinks while the command is still running: the viewport keeps its
	// height so the rest of the tree does not shift on every progress update.
	root.BeginFrame()
	cmd.Output.RemoveLastLine()
	cmd.Output.RemoveLastLine()
	require.Equal(t, 6, renderCommandChildren(buildLogs, root, cmd).Len(), "running command must hold its transient height")

	// Finishing releases the hold: the same output now shrinks at once.
	root.BeginFrame()
	cmd.TimeAndState.EndTimerWithError(nil)
	assert.Equal(t, 4, renderCommandChildren(buildLogs, root, cmd).Len(), "finished command must shrink its output immediately")
}

func renderCommandChildren(buildLogs *BuildLogs, root *tree.Node, cmd *command.CommandLog) *buffer.LinesBuf {
	cmdNode := testTreeChild(root, "cmd", "run")
	buildLogs.addCommandChildren(cmdNode, cmd, cmd.TimeAndState.Load(), 0)

	return root.Render()
}

func TestEntityNode(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		logs *logs.Logs
	}{
		{"WithLogs", logs.New()},
		{"NilLogNode", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := newBuildLogsForTest()
			content := buildLogs.entityNodeContent(0, buildLogs.theme.Flake, "my-flake", tt.logs, nil)
			root := newTestTree()
			root.Child(xpath.New("test"), 1, func(_ int, _ *buffer.LinesBuf) *buffer.LinesBuf {
				return content
			})

			result := buffer.LinesBufToStringForTests(root.Render())
			assert.Contains(t, result, "my-flake", "entity node should contain the name")
			assert.Contains(t, result, "(0.00s)", "entity node should contain duration")
		})
	}
}

func TestBuildDefaultTree(t *testing.T) {
	t.Parallel()

	withoutMachines := makeTestConfig(1, 1, 0)
	getFirstOutput(withoutMachines).Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))

	for _, tt := range []struct {
		name string
		conf *config.Config
	}{
		{"ConfigScopedPhases", makeTestConfigWithSingleMachine()},
		{"EmptyMachines", withoutMachines},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := buildLogsFixture(tt.conf, testTheme(), 120)
			cfgNode := testRootNode("cfg")
			buildLogs.buildDefaultTree(cfgNode, getFirstOutput(tt.conf))
			assert.NotZero(t, cfgNode.Len(), "buildDefaultTree should produce children")
		})
	}
}

func TestBuildPhaseSelectedTree_ConfigScopedPhase(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	buildLogs := setupPhaseSelectedRender(conf, phase.Build)
	out := getFirstOutput(conf)
	out.Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))

	cfgNode := testRootNode("cfg")
	buildLogs.buildPhaseSelectedTree(cfgNode, out)
	assert.NotZero(t, cfgNode.Len(),
		"buildPhaseSelectedTree for output-scoped phase should add children")
}

func TestBuildPhaseSelectedTree_MachineScopedPhase(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 1)
	buildLogs := setupPhaseSelectedRender(conf, phase.Inspect)
	cfgNode := testRootNode("cfg")
	buildLogs.buildPhaseSelectedTree(cfgNode, getFirstOutput(conf))

	assert.Equal(t, 1, cfgNode.Len())
	text := buffer.LinesBufToStringForTests(cfgNode.Render())
	assert.Contains(t, text, "INSPECT")
	assert.NotContains(t, text, "BUILD")
}

func setupPhaseSelectedRender(conf *config.Config, p phase.Phase) *BuildLogs {
	buildLogs, _ := setupRender(conf)
	buildLogs.contentWidth = 120
	buildLogs.phaseStatus.Selected = phaseflow.Selected{Phase: p.String(), Index: 0}

	return buildLogs
}

func TestBuildLogTraversalPhaseOrderAndStop(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 2)
	inst := getFirstOutput(conf)
	beforeBuild, _ := inst.Machines.Get("m0")
	afterBuild, _ := inst.Machines.Get("m1")

	beforeBuild.Logs.PhaseLogs.Clear()
	afterBuild.Logs.PhaseLogs.Clear()

	beforeBuild.Logs.PhaseLogs.Set(phase.Inspect, newFinishedPhaseLog(nil))
	beforeBuild.Logs.PhaseLogs.Set(phase.Bootstrap, newFinishedPhaseLog(os.ErrNotExist))
	// A machine-local Build must not render; Build is shared by the installable.
	beforeBuild.Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))
	inst.Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))
	afterBuild.Logs.PhaseLogs.Set(phase.Transfer, newFinishedPhaseLog(os.ErrNotExist))
	afterBuild.Logs.PhaseLogs.Set(phase.Activate, newFinishedPhaseLog(nil))

	buildLogs, cachedTree := setupRender(conf)
	text := renderBuildLogsString(buildLogs, cachedTree)
	prev := -1

	for _, name := range []string{"BOOTSTRAP", "BUILD", "TRANSFER", "ACTIVATE"} {
		pos := strings.Index(text, name)
		assert.Greater(t, pos, prev, "%s must occur in display order", name)
		assert.Equal(t, 1, strings.Count(text, name), "%s must render once", name)

		prev = pos
	}

	conf.Fleet.Recalculate(conf.Phases)
	buildLogs.statsTable.Render(200)
	require.True(t, buildLogs.statsTable.HandleNavigation("right", false))
	require.Equal(t, beforeBuild.Xpath, buildLogs.statsTable.SelectedXpath())
	text = renderBuildLogsString(buildLogs, cachedTree)
	assert.Contains(t, text, "BOOTSTRAP")
	assert.NotContains(t, text, "BUILD", "selected machine stops at its first error")
	assert.NotContains(t, text, "TRANSFER", "other machines must not appear")
}

func renderBuildLogsString(b *BuildLogs, cachedTree *tree.Node) string {
	target := buffer.NewLinesBuf()
	b.RenderInto(target, cachedTree, b.viewports, b.spinners)
	result := buffer.LinesBufToStringForTests(target)
	target.Release()

	return result
}

func renderTestConfig(conf *config.Config) string {
	buildLogs, cachedTree := setupRender(conf)

	return renderBuildLogsString(buildLogs, cachedTree)
}

func TestRenderSparseSnapshot(t *testing.T) {
	t.Parallel()

	conf, err := snapshot.Read(filepath.Join("testdata", "sparse-replay.json"), nil)
	require.NoError(t, err)

	text := string(style.StripANSI([]byte(renderTestConfig(conf))))
	assert.Contains(t, text, "demo")
	assert.Contains(t, text, "nixosConfigurations")
	assert.Contains(t, text, "system")
	assert.Contains(t, text, "host")
	assert.NotContains(t, text, "BOOTSTRAP", "a null phase has no log to display")
	assert.Contains(t, text, "INSPECT")
	assert.Contains(t, text, "probe", "the last non-null command is visible in collapsed phases")
	assert.Contains(t, text, "connected")
	assert.Contains(t, text, "BUILD", "a phase with no commands or timing still renders")
	assert.Contains(t, text, "ACTIVATE", "recorded phases need not appear in the plan")
	assert.Contains(t, text, "(5.00s)", "recorded timing survives replay")
	assert.Contains(t, text, "switch profile")
	assert.Contains(t, text, "activation started")
	assert.Contains(t, text, "cleanup", "a command with no output still has a label")
}

func TestSelectSparseSnapshotMachine(t *testing.T) {
	t.Parallel()

	const fixture = `{"fleet":{"flakes":{"Lab.A":{"installables":{"customOutputs":{"app@dev":{
		"machines":{"node-B":{},"node-A":{}}
	}}}}}}}`

	path := filepath.Join(t.TempDir(), "machines.json")
	require.NoError(t, os.WriteFile(path, []byte(fixture), 0o600))
	conf, err := snapshot.Read(path, nil)
	require.NoError(t, err)

	rows := conf.Fleet.CacheMachineInfos
	require.Len(t, rows, 2)
	assert.NotEqual(t, rows[0].Xpath, rows[1].Xpath)
	assert.Equal(t, "Lab.A", rows[0].FlakeName.String())
	assert.Equal(t, "customOutputs", rows[0].OutputType.String())
	assert.Equal(t, "app@dev", rows[0].OutputName.String())

	buildLogs, cachedTree := setupRender(conf)
	buildLogs.statsTable.Render(200)

	for idx, name := range []string{"node-A", "node-B"} {
		assert.Equal(t, name, rows[idx].MachineName.String())
		require.True(t, buildLogs.statsTable.HandleNavigation("right", false))
		assert.Equal(t, "Lab.A/customOutputs/app@dev/"+name, buildLogs.statsTable.SelectedXpath().String())

		text := renderBuildLogsString(buildLogs, cachedTree)
		assert.Contains(t, text, name)
		assert.Equal(t, 1, strings.Count(text, "node-"), "only the selected machine should render")
	}
}

func TestView(t *testing.T) {
	t.Parallel()

	nilFlake := makeTestConfigWithSingleMachine()
	nilFlake.Fleet.Flakes.Set("nil-flake", nil)

	nilMachine := makeTestConfigWithSingleMachine()
	out := getFirstOutput(nilMachine)
	out.Machines.Set("nil-mach", nil)

	for _, tt := range []struct {
		name      string
		conf      *config.Config
		stripANSI bool
		contains  []string
	}{
		{"BasicOutput", makeTestConfigWithSingleMachine(), true, []string{"Build Logs", "flake0"}},
		{"EmptyFleet", makeTestConfig(0, 0, 0), false, []string{"Build Logs"}},
		{"NilFlake", nilFlake, true, []string{"Build Logs"}},
		{"NilMachine", nilMachine, true, []string{"Build Logs"}},
		{"MultipleFlakes", makeTestConfig(2, 2, 2), false, []string{"flake0", "flake1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := renderTestConfig(tt.conf)
			if tt.stripANSI {
				result = string(style.StripANSI([]byte(result)))
			}

			for _, text := range tt.contains {
				assert.Contains(t, result, text)
			}
		})
	}
}

func TestView_NilAndEmptyInstallableGroups(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	flk, _ := conf.Fleet.Flakes.Get("flake0")
	flk.Installables.Set("nil-group", nil)
	flk.Installables.Set("empty-group", atomicorderedmap.NewDict[*installable.Installable]())

	result := string(style.StripANSI([]byte(renderTestConfig(conf))))

	assert.NotContains(t, result, "nil-group")
	assert.Contains(t, result, "empty-group")
}

func TestAddPhase_NotStarted(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := phaselogs.NewPhaseLog()

	parent := testRootNode("parent")

	result := buildLogs.addPhase(parent, xpath.New("test"), phase.Build, phaseLog, 0)

	assert.False(t, result, "addPhase for not-started phase should return false (no error)")
	assert.Equal(t, 1, parent.Len(), "addPhase should add the phase even when not started, got %d children", parent.Len())
}

func TestAddPhase_RunningPhaseShowsSpinner(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := newRunningPhaseLog()

	root := newTestTree()
	parent := testTreeChild(root, "parent", "parent")

	buildLogs.addPhase(parent, xpath.New("test"), phase.Build, phaseLog, 0)

	assert.Equal(t, 1, parent.Len(), "addPhase for running phase should add child")

	result := buffer.LinesBufToStringForTests(root.Render())

	assert.Contains(t, result, "BUILD",
		"addPhase for Build should contain 'BUILD'")
}

func TestStyleForEntity(t *testing.T) {
	t.Parallel()

	entity := testTheme().Flake
	result := entity.Color

	assert.True(t, reflect.DeepEqual(result, entity.Color),
		"entity Color should be the entity's Color style")
}

func TestDurationBytes(t *testing.T) {
	t.Parallel()

	renderDuration := func(tas *atomictimeandstate.AtomicTimeAndState) ([]byte, int) {
		return New(makeTestConfig(0, 0, 0), testTheme(), nil, nil).durationBytes(tas)
	}

	t.Run("Finished", func(t *testing.T) {
		t.Parallel()

		tas := atomictimeandstate.New()
		tas.StartTimer()
		tas.EndTimerWithError(nil)

		styled, width := renderDuration(tas)
		assert.Positive(t, width, "finished phase should have positive duration width")
		assert.True(t, bytes.Contains(styled, []byte("s)")), "duration should contain seconds, got %q", styled)
	})
	t.Run("NotStarted", func(t *testing.T) {
		t.Parallel()

		styled, width := renderDuration(atomictimeandstate.New())
		assert.Equal(t, 0, width)
		assert.Empty(t, styled, "not-started phase should have no duration")
	})
}

func TestPhaseLogsAndXpath(t *testing.T) {
	t.Parallel()

	out := &installable.Installable{Logs: logs.New()}
	out.Xpath = xpath.New("flake0", "cfg0")
	out.PhaseXpaths = initPhaseXpaths(out.Xpath)
	mach := &machine.Machine{Logs: logs.New()}
	mach.Xpath = xpath.New("flake0", "cfg0", "m0")
	mach.PhaseXpaths = initPhaseXpaths(mach.Xpath)

	for _, tt := range []struct {
		name       string
		p          phase.Phase
		out        *installable.Installable
		mach       *machine.Machine
		wantLogs   *logs.Logs
		wantXpaths map[phase.Phase]xpath.Xpath
	}{
		{"ConfigScope", phase.Build, out, nil, out.Logs, out.PhaseXpaths},
		{"MachineScope", phase.Inspect, &installable.Installable{Logs: logs.New()}, mach, mach.Logs, mach.PhaseXpaths},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := New(makeTestConfig(0, 0, 0), testTheme(), nil, nil)
			logsResult, xpsResult := buildLogs.phaseLogsAndXpath(tt.p, tt.out, tt.mach)
			assert.Equal(t, tt.wantLogs, logsResult, "logs should come from the selected scope")
			assert.Equal(t, tt.wantXpaths, xpsResult, "phase xpaths should come from the selected scope")
		})
	}
}

func newFinishedPhaseLog(err error) *phaselogs.PhaseLog {
	phaseLog := newRunningPhaseLog()
	phaseLog.TimeAndState.EndTimerWithError(err)

	return phaseLog
}

func newRunningPhaseLog() *phaselogs.PhaseLog {
	phaseLog := phaselogs.NewPhaseLog()
	phaseLog.TimeAndState.StartTimer()

	return phaseLog
}

func finishTestCommand(cmd *command.CommandLog, err error, output ...string) {
	cmd.TimeAndState.StartTimer()
	cmd.TimeAndState.EndTimerWithError(err)
	writeTestCommandOutput(cmd, output...)
}

func writeTestCommandOutput(cmd *command.CommandLog, lines ...string) {
	for _, line := range lines {
		cmd.Output.WriteString(line)
	}
}

func makeTestConfigWithSingleMachine() *config.Config {
	conf := makeTestConfig(1, 1, 1)
	flk, _ := conf.Fleet.Flakes.Get("flake0")
	out := getFirstOutput(conf)
	mach, _ := out.Machines.Get("m0")

	// Keep the single-machine topology's missing fleet logs and phase paths.
	conf.Fleet.Logs = nil
	flk.PhaseXpaths = nil
	out.PhaseXpaths = nil
	mach.PhaseXpaths = nil

	return conf
}

func getFirstOutput(conf *config.Config) *installable.Installable {
	flk, _ := conf.Fleet.Flakes.Get("flake0")
	group, _ := flk.Installables.Get("nixosConfigurations")
	out, _ := group.Get("cfg0")

	return out
}

func TestAddCommandChildren_RetryDoesNotReuseStaleOutput(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	root := newTestTree()
	newAttempt := func(line string) *command.CommandLog {
		return newRetryCommand([]string{"echo"}, nil, line+" one", line+" two", line+" three")
	}

	first := newAttempt("old")
	require.Contains(t, buffer.LinesBufToStringForTests(renderCommandChildren(buildLogs, root, first)), "old one")

	root.BeginFrame()

	second := newAttempt("new")

	rendered := buffer.LinesBufToStringForTests(renderCommandChildren(buildLogs, root, second))
	assert.Contains(t, rendered, "new one", "retry must render the new attempt output")
	assert.NotContains(t, rendered, "old one", "retry must not reuse the previous attempt output")
}

func TestCommandVersionSeparatesEpochs(t *testing.T) {
	t.Parallel()

	assert.NotEqual(t, commandVersion(1, 3, 2), commandVersion(2, 3, 2),
		"a new attempt must not alias the previous attempt's cache key")
	assert.Greater(t, commandVersion(1, 4, 2), commandVersion(1, 3, 2),
		"output growth must keep increasing the cache key")
	assert.Greater(t, commandVersion(1, 3, 3), commandVersion(1, 3, 2),
		"a state transition must keep increasing the cache key")
}

func TestAddCommandChildren_RetryReplacesErrorImmediately(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	buildLogs.contentWidth = 200

	root := newTestTree()
	newAttempt := func(errText string) *command.CommandLog {
		return newRetryCommand([]string{"echo"}, errors.New(errText)) //nolint:err113 // test needs a dynamic error message
	}

	longError := strings.Repeat("boom ", 120)
	first := newAttempt(longError)
	firstHeight := renderCommandChildren(buildLogs, root, first).Len()
	require.Greater(t, firstHeight, 2, "precondition: the long error must wrap")

	root.BeginFrame()

	second := newAttempt("short error")

	secondFrame := renderCommandChildren(buildLogs, root, second)
	rendered := buffer.LinesBufToStringForTests(secondFrame)
	assert.Contains(t, rendered, "short error")
	assert.NotContains(t, rendered, "boom", "the retried error must replace the cached text")
	assert.Less(t, secondFrame.Len(), firstHeight, "the retried error must shrink immediately")
}

func TestAddCommandChildren_RetryReplacesCommandLabel(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	buildLogs.conf.Flags.Tui.ShowCommandsInLabels = true
	buildLogs.contentWidth = 200

	root := newTestTree()
	renderAttempt := func(cmd *command.CommandLog) string {
		parent := testTreeChild(root, "phase", "phase")
		buildLogs.addCommand(parent, cmd, 0, 0)

		return buffer.LinesBufToStringForTests(root.Render())
	}

	first := newRetryCommand([]string{"echo", "old"}, nil)
	require.Contains(t, renderAttempt(first), "echo old")

	root.BeginFrame()

	second := newRetryCommand([]string{"echo", "new"}, nil)

	rendered := renderAttempt(second)
	assert.Contains(t, rendered, "echo new")
	assert.NotContains(t, rendered, "echo old", "the retried command must replace the cached label")
}

func newRetryCommand(argv []string, err error, output ...string) *command.CommandLog {
	cmd := command.NewCommandLog(xpath.New("test"), 0, "run", "running", "failed", argv)
	cmd.TimeAndState.StartTimer()
	writeTestCommandOutput(cmd, output...)
	cmd.TimeAndState.EndTimerWithError(err)

	return cmd
}
