package buildlogs

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/theme"
	configtree "github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/logs/phaselogs"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/tui/phaseflow"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomictimeandstate"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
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

// testPhaseXpaths builds a PhaseXpaths map from a base xpath like Init does.
func testPhaseXpaths(base string) map[phase.Phase]xpath.Xpath {
	return initPhaseXpaths(xpath.New(base))
}

func lb(s string) *buffer.LinesBuf {
	buf := buffer.NewLinesBuf()
	buf.WriteLine([]byte(s))

	return buf
}

func testRootNode(s string) *tree.Node {
	return testTreeChild(tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs()), s, s)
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

	buildLogs := newBuildLogsForTest()
	buildLogs.contentWidth = 80

	line := buildLogs.layoutLineStyled(0, 0, style.NewStyle(), []byte("left"), []byte("right"), 4, 5, nil)

	assert.Contains(t, buffer.LinesBufToStringForTests(line), "left",
		"layoutLine should contain left text")
	assert.Contains(t, buffer.LinesBufToStringForTests(line), "right",
		"layoutLine should contain right text")
}

func TestLayoutLine_NarrowWidth(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	buildLogs.contentWidth = 20

	line := buildLogs.layoutLineStyled(6, 2, style.NewStyle(), []byte("BUILD"), []byte("(1.23s)"), 5, 7, nil)

	assert.Contains(t, buffer.LinesBufToStringForTests(line), "BUILD",
		"layoutLine should contain left text")
	assert.Contains(t, buffer.LinesBufToStringForTests(line), "(1.23s)",
		"layoutLine should contain right text")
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

func TestSpinnerOrIcon_NotStarted(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	tas := &atomictimeandstate.TimeAndState{}

	result := buildLogs.spinnerOrIcon(xpath.New("test"), []byte("icon"), tas)
	assert.Empty(t, result)
}

func TestSpinnerOrIcon_Finished(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	tas := atomictimeandstate.New()
	tas.StartTimer()
	tas.EndTimerWithError(nil)
	tasLoaded := tas.Load()

	result := buildLogs.spinnerOrIcon(xpath.New("test"), []byte("OK"), tasLoaded)
	assert.Equal(t, "OK ", string(result), "spinnerOrIcon for finished = %q, want %q", result, "OK ")
}

func TestSpinnerOrIcon_Running(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	tas := atomictimeandstate.New()
	tas.StartTimer()
	tasLoaded := tas.Load()

	result := buildLogs.spinnerOrIcon(xpath.New("test"), []byte("OK"), tasLoaded)
	assert.NotEmpty(t, result, "spinnerOrIcon for running should return spinner, got empty")
	assert.NotEqual(t, "OK ", string(result), "spinnerOrIcon for running should NOT return finished icon")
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
			hasError := newBuildLogsForTest().addPhaseFromLogs(parent, tt.node, testPhaseXpaths("test"), tt.p, 0)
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
	phaseLogs := inst.Machines[0].Value.Logs.PhaseLogs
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

	buildLogs := newBuildLogsForTest()

	phaseLog := newFinishedPhaseLog(nil)
	phaseLog.CommandLogs = nil

	phaseNode := testRootNode("phase")

	hasError := buildLogs.addCommands(phaseNode, phaseLog, phase.Build, 0)

	assert.False(t, hasError, "addCommands with nil CommandLogs and no error should return false")
}

func TestAddCommands_WithCommandError(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := newFinishedPhaseLog(os.ErrNotExist)

	cmd := phaseLog.NewCommand(xpath.New("test"), "test cmd", "running", "failed", []string{"echo", "test"}, 0)
	cmd.TimeAndState.StartTimer()
	cmd.TimeAndState.EndTimerWithError(os.ErrNotExist)
	cmd.Output.Write([]byte("error output"))

	phaseNode := testRootNode("phase")

	hasError := buildLogs.addCommands(phaseNode, phaseLog, phase.Build, 0)

	assert.True(t, hasError, "addCommands should return true when command has error")
	assert.NotZero(t, phaseNode.Len(), "addCommands should add command children")
}

func TestAddCommands_HideablePhaseOnlyLastCommandShown(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	phaseLog := newFinishedPhaseLog(nil)
	addTestCommands(phaseLog, "cmd1", "cmd2", "cmd3")

	phaseNode := testRootNode("phase")

	buildLogs.addCommands(phaseNode, phaseLog, phase.Inspect, 0)

	assert.Equal(t, 1, phaseNode.Len(), "addCommands for hideable phase should show only last command, got %d children", phaseNode.Len())
}

func TestAddCommands_HideableVsNonHideablePhase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		phaseI   phase.Phase
		showAll  bool
		wantCmds int
	}{
		{"hideable_show_all", phase.Inspect, true, 2},
		{"hideable_default", phase.Inspect, false, 1},
		{"non_hideable_show_all", phase.Build, true, 2},
		{"non_hideable_default", phase.Build, false, 2},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			buildLogs := newBuildLogsForTest()
			buildLogs.conf.Flags.Tui.ShowAllBuildLogs = testCase.showAll
			phaseLog := newFinishedPhaseLog(nil)
			addTestCommands(phaseLog, "cmd1", "cmd2")

			phaseNode := testRootNode("phase")

			buildLogs.addCommands(phaseNode, phaseLog, testCase.phaseI, 0)

			assert.Equal(t, testCase.wantCmds, phaseNode.Len(), "got %d children, want %d", phaseNode.Len(), testCase.wantCmds)
		})
	}
}

func addTestCommands(log *phaselogs.PhaseLog, descriptions ...string) {
	for _, description := range descriptions {
		cmd := log.NewCommand(xpath.New("test"), description, "running", "failed", []string{description}, 0)
		cmd.TimeAndState.StartTimer()
		cmd.TimeAndState.EndTimerWithError(nil)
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
	cmd.TimeAndState.StartTimer()
	cmd.TimeAndState.EndTimerWithError(nil)
	cmd.Output.Write([]byte("output line"))

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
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
	failed.TimeAndState.StartTimer()
	failed.TimeAndState.EndTimerWithError(os.ErrNotExist)
	failed.Output.Write([]byte("first activation failed output"))

	rollback := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"rollback"}, 0)
	rollback.TimeAndState.StartTimer()
	rollback.TimeAndState.EndTimerWithError(nil)
	rollback.Output.Write([]byte("rollback output"))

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

func TestAddCommandChildren_WithOutputAndError(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	cmd := newFinishedCommandLog("test cmd", os.ErrNotExist)
	cmd.Output.Write([]byte("build output line 1"))
	cmd.Output.Write([]byte("build output line 2"))

	cmdNode := testRootNode("cmd")
	tas := cmd.TimeAndState.Load()

	buildLogs.addCommandChildren(cmdNode, cmd, tas, 0)

	assert.GreaterOrEqual(t, cmdNode.Len(), 2,
		"addCommandChildren should add output and error children, got %d", cmdNode.Len())
}

func TestAddCommandChildren_NoOutputNoError(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	cmd := newFinishedCommandLog("test cmd", nil)

	cmdNode := testRootNode("cmd")
	tas := cmd.TimeAndState.Load()

	buildLogs.addCommandChildren(cmdNode, cmd, tas, 0)

	assert.Equal(t, 0, cmdNode.Len(),
		"addCommandChildren with no output and no error should add 0 children, got %d", cmdNode.Len())
}

func TestAddCommandChildren_FinishedOutputShrinksImmediately(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	cmd := command.NewCommandLog(xpath.New("test"), 0, "run", "running", "failed", []string{"echo"})
	cmd.TimeAndState.StartTimer()
	cmd.Output.Write([]byte("one"))
	cmd.Output.Write([]byte("two"))
	cmd.Output.Write([]byte("three"))

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	addNode := func() *tree.Node {
		return testTreeChild(root, "cmd", "run")
	}

	cmdNode := addNode()
	buildLogs.addCommandChildren(cmdNode, cmd, cmd.TimeAndState.Load(), 0)
	require.Equal(t, 6, root.Render().Len(), "command label + 3-line output box")

	// Output shrinks while the command is still running: the viewport keeps its
	// height so the rest of the tree does not shift on every progress update.
	root.BeginFrame()

	cmdNode = addNode()

	cmd.Output.RemoveLastLine()
	cmd.Output.RemoveLastLine()
	buildLogs.addCommandChildren(cmdNode, cmd, cmd.TimeAndState.Load(), 0)
	require.Equal(t, 6, root.Render().Len(), "running command must hold its transient height")

	// Finishing releases the hold: the same output now shrinks at once.
	root.BeginFrame()

	cmdNode = addNode()

	cmd.TimeAndState.EndTimerWithError(nil)
	buildLogs.addCommandChildren(cmdNode, cmd, cmd.TimeAndState.Load(), 0)
	assert.Equal(t, 4, root.Render().Len(), "finished command must shrink its output immediately")
}

func TestEntityNode(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	logNode := logs.New()
	content := buildLogs.entityNodeContent(0, buildLogs.theme.Flake, "my-flake", logNode, nil)

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	root.Child(xpath.New("test"), 1, func(_ int, _ *buffer.LinesBuf) *buffer.LinesBuf {
		return content
	})

	result := buffer.LinesBufToStringForTests(root.Render())

	assert.Contains(t, result, "my-flake",
		"entityNode should contain the name")
	assert.Contains(t, result, "(0.00s)",
		"entityNode should contain duration")
}

func TestEntityNode_NilLogNode(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	content := buildLogs.entityNodeContent(0, buildLogs.theme.Flake, "my-flake", nil, nil)

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	root.Child(xpath.New("test"), 1, func(_ int, _ *buffer.LinesBuf) *buffer.LinesBuf {
		return content
	})

	result := buffer.LinesBufToStringForTests(root.Render())

	assert.Contains(t, result, "my-flake",
		"entityNode with nil logNode should still contain the name")
	assert.Contains(t, result, "(0.00s)",
		"entityNode with nil logNode should show 0.00s duration")
}

func TestBuildDefaultTree_ConfigScopedPhases(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	buildLogs := buildLogsFixture(conf, testTheme(), 120)

	out := getFirstOutput(conf)

	cfgNode := testRootNode("cfg")

	buildLogs.buildDefaultTree(cfgNode, out)

	assert.NotZero(t, cfgNode.Len(), "buildDefaultTree should produce children")
}

func TestBuildDefaultTree_EmptyMachines(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 0)
	buildLogs := buildLogsFixture(conf, testTheme(), 120)

	out := getFirstOutput(conf)

	out.Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))

	cfgNode := testRootNode("cfg")

	buildLogs.buildDefaultTree(cfgNode, out)

	assert.NotZero(t, cfgNode.Len(),
		"buildDefaultTree should produce config-scoped phases even with no machines")
}

func TestBuildPhaseSelectedTree_ConfigScopedPhase(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	buildLogs, _ := setupRender(conf)
	buildLogs.contentWidth = 120

	out := getFirstOutput(conf)

	out.Logs.PhaseLogs.Set(phase.Build, newFinishedPhaseLog(nil))

	buildLogs.phaseStatus.Selected = phaseflow.Selected{Phase: phase.Build.String(), Index: 0}

	cfgNode := testRootNode("cfg")

	buildLogs.buildPhaseSelectedTree(cfgNode, out)

	assert.NotZero(t, cfgNode.Len(),
		"buildPhaseSelectedTree for output-scoped phase should add children")
}

func TestBuildPhaseSelectedTree_MachineScopedPhase(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 1)
	buildLogs, _ := setupRender(conf)
	buildLogs.contentWidth = 120

	out := getFirstOutput(conf)

	buildLogs.phaseStatus.Selected = phaseflow.Selected{Phase: phase.Inspect.String(), Index: 0}

	cfgNode := testRootNode("cfg")

	buildLogs.buildPhaseSelectedTree(cfgNode, out)
	assert.Equal(t, 1, cfgNode.Len())
	text := buffer.LinesBufToStringForTests(cfgNode.Render())
	assert.Contains(t, text, "INSPECT")
	assert.NotContains(t, text, "BUILD")
}

func TestBuildLogTraversalPhaseOrderAndStop(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(1, 1, 2)
	inst := getFirstOutput(conf)
	beforeBuild := inst.Machines[0].Value
	afterBuild := inst.Machines[1].Value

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

func TestView_BasicOutput(t *testing.T) {
	t.Parallel()

	result := renderTestConfig(makeTestConfigWithSingleMachine())

	stripped := string(style.StripANSI([]byte(result)))

	assert.Contains(t, stripped, "Build Logs",
		"View should contain 'Build Logs' header")
	assert.Contains(t, stripped, "flake0",
		"View should contain flake name")
}

func TestView_EmptyFleet(t *testing.T) {
	t.Parallel()

	result := renderTestConfig(makeTestConfig(0, 0, 0))

	assert.Contains(t, result, "Build Logs",
		"View should contain 'Build Logs' header even with empty fleet")
}

func TestView_NilFlake(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	conf.Fleet.Flakes = append(conf.Fleet.Flakes, configtree.Entry[*flake.Flake]{Key: "nil-flake"})

	result := renderTestConfig(conf)

	assert.Contains(t, string(style.StripANSI([]byte(result))), "Build Logs",
		"View should contain 'Build Logs' header")
}

func TestView_NilMachine(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	out := getFirstOutput(conf)
	out.Machines = append(out.Machines, configtree.Entry[*machine.Machine]{Key: "nil-mach"})

	result := renderTestConfig(conf)

	assert.Contains(t, string(style.StripANSI([]byte(result))), "Build Logs",
		"View should contain 'Build Logs' header")
}

func TestView_NilAndEmptyInstallableGroups(t *testing.T) {
	t.Parallel()

	conf := makeTestConfigWithSingleMachine()
	flk := conf.Fleet.Flakes[0].Value
	flk.Installables = append(flk.Installables,
		configtree.Entry[configtree.Entries[*installable.Installable]]{Key: "nil-group"},
		configtree.Entry[configtree.Entries[*installable.Installable]]{
			Key: "empty-group", Value: configtree.Entries[*installable.Installable]{},
		},
	)
	result := string(style.StripANSI([]byte(renderTestConfig(conf))))

	assert.NotContains(t, result, "nil-group")
	assert.Contains(t, result, "empty-group")
}

func TestView_MultipleFlakes(t *testing.T) {
	t.Parallel()

	result := renderTestConfig(makeTestConfig(2, 2, 2))

	assert.Contains(t, result, "flake0",
		"View should contain first flake name")
	assert.Contains(t, result, "flake1",
		"View should contain second flake name")
}

func TestAddPhase_NotStarted(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := newNotStartedPhaseLog()

	parent := testRootNode("parent")

	result := buildLogs.addPhase(parent, xpath.New("test"), phase.Build, phaseLog, 0)

	assert.False(t, result, "addPhase for not-started phase should return false (no error)")
	assert.Equal(t, 1, parent.Len(), "addPhase should add the phase even when not started, got %d children", parent.Len())
}

func TestAddPhase_RunningPhaseShowsSpinner(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()

	phaseLog := newRunningPhaseLog()

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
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

func TestDurationBytes_Finished(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(0, 0, 0)
	buildLogs := New(conf, testTheme(), nil, nil)

	tas := atomictimeandstate.New()
	tas.StartTimer()
	tas.EndTimerWithError(nil)

	styled, width := buildLogs.durationBytes(tas)

	assert.Positive(t, width, "durationBytes for finished phase should have positive width, got %d", width)
	assert.True(t, bytes.Contains(styled, []byte("s)")),
		"durationBytes result should contain seconds, got %q", styled)
}

func TestDurationBytes_NotStarted(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(0, 0, 0)
	buildLogs := New(conf, testTheme(), nil, nil)

	tas := atomictimeandstate.New()

	styled, width := buildLogs.durationBytes(tas)

	assert.Equal(t, 0, width)
	assert.Empty(t, styled,
		"durationBytes for not-started should return empty, got %q", styled)
}

func TestPhaseLogsAndXpath_ConfigScope(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(0, 0, 0)
	buildLogs := New(conf, testTheme(), nil, nil)

	out := &installable.Installable{}
	out.Logs = logs.New()
	out.Xpath = xpath.New("flake0", "cfg0")
	out.PhaseXpaths = testPhaseXpaths(out.Xpath.String())

	logsResult, xpsResult := buildLogs.phaseLogsAndXpath(phase.Build, out, nil)

	assert.Equal(t, out.Logs, logsResult,
		"phaseLogsAndXpath for output scope should return out.Logs")
	assert.Equal(t, out.PhaseXpaths, xpsResult,
		"phaseLogsAndXpath for output scope should return out.PhaseXpaths")
}

func TestPhaseLogsAndXpath_MachineScope(t *testing.T) {
	t.Parallel()

	conf := makeTestConfig(0, 0, 0)
	buildLogs := New(conf, testTheme(), nil, nil)

	out := &installable.Installable{}
	out.Logs = logs.New()

	mach := &machine.Machine{}
	mach.Logs = logs.New()
	mach.Xpath = xpath.New("flake0", "cfg0", "m0")
	mach.PhaseXpaths = testPhaseXpaths(mach.Xpath.String())

	logsResult, xpsResult := buildLogs.phaseLogsAndXpath(phase.Inspect, out, mach)

	assert.Equal(t, mach.Logs, logsResult,
		"phaseLogsAndXpath for machine scope should return m.Logs")
	assert.Equal(t, mach.PhaseXpaths, xpsResult,
		"phaseLogsAndXpath for machine scope should return m.PhaseXpaths")
}

func newFinishedPhaseLog(err error) *phaselogs.PhaseLog {
	phaseLog := phaselogs.NewPhaseLog()
	phaseLog.TimeAndState.StartTimer()
	phaseLog.TimeAndState.EndTimerWithError(err)

	return phaseLog
}

func newRunningPhaseLog() *phaselogs.PhaseLog {
	phaseLog := phaselogs.NewPhaseLog()
	phaseLog.TimeAndState.StartTimer()

	return phaseLog
}

func newNotStartedPhaseLog() *phaselogs.PhaseLog {
	return phaselogs.NewPhaseLog()
}

func newFinishedCommandLog(description string, err error) *command.CommandLog {
	cmd := command.NewCommandLog(xpath.New("test"), 0, description, "running", "failed", []string{"echo", "test"})
	cmd.TimeAndState.StartTimer()
	cmd.TimeAndState.EndTimerWithError(err)

	return cmd
}

func makeTestConfigWithSingleMachine() *config.Config {
	const (
		flakeName  = "flake0"
		cfgName    = "cfg0"
		outputType = "nixosConfigurations"
	)

	flakeObj := &flake.Flake{}
	flakeObj.Name = stringbyte.StringByte(flakeName)
	flakeObj.Xpath = xpath.New(flakeName)
	flakeObj.Logs = logs.New()

	out := &installable.Installable{}
	out.Name = installable.AttributeName(cfgName)
	out.Type = installable.FlakeOutputType(outputType)
	out.Xpath = xpath.New(flakeName, cfgName)
	out.Logs = logs.New()

	mach := newTestMachine(allPhases, machineRunning)
	mach.Name = "m0"
	mach.Xpath = xpath.New(flakeName, cfgName, "m0")
	out.Machines = configtree.Entries[*machine.Machine]{{Key: "m0", Value: mach}}

	flakeObj.Installables = configtree.Entries[configtree.Entries[*installable.Installable]]{
		{Key: outputType, Value: configtree.Entries[*installable.Installable]{{Key: cfgName, Value: out}}},
	}

	return &config.Config{
		Fleet:  &fleet.Fleet{Flakes: configtree.Entries[*flake.Flake]{{Key: flakeName, Value: flakeObj}}},
		Phases: allPhases,
	}
}

func getFirstOutput(conf *config.Config) *installable.Installable {
	for _, entry := range conf.Fleet.Flakes {
		if entry.Value == nil {
			continue
		}

		for _, output := range entry.Value.AllInstallables() {
			if output.Value != nil {
				return output.Value
			}
		}
	}

	return nil
}

func TestAddCommandChildren_RetryDoesNotReuseStaleOutput(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	addNode := func() *tree.Node {
		return testTreeChild(root, "cmd", "run")
	}

	newAttempt := func(line string) *command.CommandLog {
		return newRetryCommand([]string{"echo"}, nil, line+" one", line+" two", line+" three")
	}

	first := newAttempt("old")
	cmdNode := addNode()
	buildLogs.addCommandChildren(cmdNode, first, first.TimeAndState.Load(), 0)
	require.Contains(t, buffer.LinesBufToStringForTests(root.Render()), "old one")

	root.BeginFrame()

	cmdNode = addNode()
	second := newAttempt("new")
	buildLogs.addCommandChildren(cmdNode, second, second.TimeAndState.Load(), 0)

	rendered := buffer.LinesBufToStringForTests(root.Render())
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

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	addNode := func() *tree.Node {
		return testTreeChild(root, "cmd", "run")
	}

	newAttempt := func(errText string) *command.CommandLog {
		return newRetryCommand([]string{"echo"}, errors.New(errText)) //nolint:err113 // test needs a dynamic error message
	}

	longError := strings.Repeat("boom ", 120)
	first := newAttempt(longError)
	cmdNode := addNode()
	buildLogs.addCommandChildren(cmdNode, first, first.TimeAndState.Load(), 0)

	firstHeight := root.Render().Len()
	require.Greater(t, firstHeight, 2, "precondition: the long error must wrap")

	root.BeginFrame()

	cmdNode = addNode()
	second := newAttempt("short error")
	buildLogs.addCommandChildren(cmdNode, second, second.TimeAndState.Load(), 0)

	rendered := buffer.LinesBufToStringForTests(root.Render())
	assert.Contains(t, rendered, "short error")
	assert.NotContains(t, rendered, "boom", "the retried error must replace the cached text")
	assert.Less(t, root.Render().Len(), firstHeight, "the retried error must shrink immediately")
}

func TestAddCommandChildren_RetryReplacesCommandLabel(t *testing.T) {
	t.Parallel()

	buildLogs := newBuildLogsForTest()
	buildLogs.conf.Flags.Tui.ShowCommandsInLabels = true
	buildLogs.contentWidth = 200

	root := tree.NewTree(testTreeStyle, TreeStep, tree.DefaultGlyphs())
	addParent := func() *tree.Node {
		return testTreeChild(root, "phase", "phase")
	}

	first := newRetryCommand([]string{"echo", "old"}, nil)
	parent := addParent()
	buildLogs.addCommand(parent, first, 0, 0)
	require.Contains(t, buffer.LinesBufToStringForTests(root.Render()), "echo old")

	root.BeginFrame()

	parent = addParent()
	second := newRetryCommand([]string{"echo", "new"}, nil)
	buildLogs.addCommand(parent, second, 0, 0)

	rendered := buffer.LinesBufToStringForTests(root.Render())
	assert.Contains(t, rendered, "echo new")
	assert.NotContains(t, rendered, "echo old", "the retried command must replace the cached label")
}

func newRetryCommand(argv []string, err error, output ...string) *command.CommandLog {
	cmd := command.NewCommandLog(xpath.New("test"), 0, "run", "running", "failed", argv)
	cmd.TimeAndState.StartTimer()

	for _, line := range output {
		cmd.Output.WriteString(line)
	}

	cmd.TimeAndState.EndTimerWithError(err)

	return cmd
}
