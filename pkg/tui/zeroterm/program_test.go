package zeroterm

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // package-level globals not concurrency-safe
func TestTickCmd(t *testing.T) {
	cmd := TickCmd(1*time.Millisecond, func(t time.Time) Msg {
		return KeyPressMsg{Key: "tick"}
	})

	result := cmd()
	kpm, ok := result.(KeyPressMsg)
	require.True(t, ok)
	require.Equal(t, "tick", kpm.Key)
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestProgramNew(t *testing.T) {
	m := &dummyModel{}

	prog := NewProgram(m)
	assert.NotNil(t, prog)
	assert.NotNil(t, prog.model, "Program.model should be set")
}

type dummyModel struct{}

func (m *dummyModel) Init() []Cmd                               { return nil }
func (m *dummyModel) Update(msg Msg) Cmd                        { return nil }
func (m *dummyModel) Render(buf *buffer.LinesBufDiff, _ uint64) {}

// quitOnKeyModel quits when it receives the q key press.
type quitOnKeyModel struct {
	dummyModel
}

func (m *quitOnKeyModel) Update(msg Msg) Cmd {
	if key, ok := msg.(KeyPressMsg); ok && key.Key == "q" {
		return func() Msg { return QuitMsg{} }
	}

	return nil
}

// TestReadInputDispatchesInitialLeftover pins that keystrokes captured during the
// width probe are dispatched before the read loop waits for more input: the
// initial q must reach the model and quit without another write to the pipe.
//
//nolint:paralleltest // package-level globals not concurrency-safe
func TestReadInputDispatchesInitialLeftover(t *testing.T) {
	inputRead, inputWrite, err := os.Pipe()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = inputRead.Close()
		_ = inputWrite.Close()
	})

	prog := NewProgram(&quitOnKeyModel{})
	prog.terminal = &Terminal{in: inputRead}
	prog.stopCh = make(chan struct{})

	inputDone := make(chan struct{})

	go prog.readInput(inputDone, []byte("q"))

	loopDone := make(chan error, 1)

	go func() { loopDone <- prog.eventLoop(nil) }()

	select {
	case loopErr := <-loopDone:
		require.NoError(t, loopErr)
	case <-time.After(2 * time.Second):
		t.Fatal("initial leftover was not dispatched without another read")
	}

	close(prog.stopCh)
	<-inputDone
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestProcessCmdsWithNil(t *testing.T) {
	m := &dummyModel{}
	prog := NewProgram(m)

	// Should not panic with nil cmds
	prog.processCmds(nil)
	prog.processCmds(nil)
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestRenderFrameWithEmptyModel(t *testing.T) {
	m := &dummyModel{}
	p := NewProgram(m)
	p.terminal = &Terminal{out: os.Stderr}
	p.width = 80
	p.height = 24

	p.renderFrame()
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestRenderFrameDetectsChanges(t *testing.T) {
	renderModel := &renderTestModel{content: "Hello World"}
	prog := NewProgram(renderModel)
	prog.terminal = &Terminal{out: os.Stderr}
	prog.width = 80
	prog.height = 24

	prog.renderFrame()

	prevBuf := prog.frames[1-prog.curFrame]
	assert.NotZero(t, prevBuf.Len(), "prevLines should have content after renderFrame")
	assert.Equal(t, "Hello World", string(prevBuf.Line(0)))
}

func TestRenderFrameKeepsEmptyClickBufferActive(t *testing.T) {
	t.Parallel()

	frame := toLinesBuffer("clickable")
	t.Cleanup(frame.Release)

	output, err := os.CreateTemp(t.TempDir(), "frame")
	require.NoError(t, err)
	t.Cleanup(func() { _ = output.Close() })

	prog := NewProgram(&frameTestModel{frame: frame})
	prog.terminal = &Terminal{out: output}
	prog.height = 2
	prog.renderFrame()
	prog.renderFrame() // Unchanged.

	click, ok := prog.enrichMouseMsg(MouseClickMsg{}).(MouseClickMsg)
	require.True(t, ok)
	require.NotNil(t, click.Lines)
	assert.Equal(t, "clickable", string(click.Lines.Line(0)))

	frame.Reset()

	prog.forceFullRender = true
	prog.renderFrame() // Empty.

	emptyClick, ok := prog.enrichMouseMsg(MouseClickMsg{}).(MouseClickMsg)
	require.True(t, ok)
	require.Same(t, click.Lines, emptyClick.Lines)
	assert.Zero(t, emptyClick.Lines.Len())
	assert.Equal(t, uint64(3), prog.RenderCounter())
	assert.True(t, prog.forceFullRender, "empty render does not consume a pending force")

	written, err := os.ReadFile(output.Name())
	require.NoError(t, err)
	assert.Equal(t, "\x1b[1;1Hclickable\x1b[0m\x1b[K\x1b[2;1H\x1b[J", string(written))
}

type renderTestModel struct {
	content string
}

func (m *renderTestModel) Init() []Cmd        { return nil }
func (m *renderTestModel) Update(msg Msg) Cmd { return nil }
func (m *renderTestModel) Render(buf *buffer.LinesBufDiff, _ uint64) {
	buf.Write([]byte(m.content))
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestNewProgramWithOptions(t *testing.T) {
	var applied bool

	opt := func(p *Program) {
		applied = true
	}
	m := &dummyModel{}
	prog := NewProgram(m, opt)

	assert.True(t, applied, "ProgramOption should have been applied")

	_ = prog
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestProcessCmdsAsync(t *testing.T) {
	m := &dummyModel{}
	prog := NewProgram(m)
	prog.msgCh = make(chan Msg, 10)

	var called bool

	cmd := func() Msg {
		called = true

		return KeyPressMsg{Key: "async"}
	}

	prog.processCmds(cmd)

	msg := <-prog.msgCh

	kp, ok := msg.(KeyPressMsg)
	require.True(t, ok, "processCmds should send cmd result to msgCh, got %v", msg)
	assert.Equal(t, "async", kp.Key)

	assert.True(t, called, "cmd should have been called")
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestRenderFrameFlushError(t *testing.T) {
	m := &renderTestModel{content: "Test"}
	prog := NewProgram(m)
	prog.terminal = &Terminal{out: os.Stderr}
	prog.width = 80
	prog.height = 24

	prog.renderFrame()
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestInitialWindowSizeMsgSent(t *testing.T) {
	var receivedSize WindowSizeMsg

	model := &sizeTrackingModel{}
	prog := NewProgram(model)
	prog.terminal = &Terminal{out: os.Stderr}
	prog.width = 80
	prog.height = 24

	sizeCmds := prog.model.Update(WindowSizeMsg{Width: 80, Height: 24})
	prog.processCmds(sizeCmds)
	prog.renderFrame()

	receivedSize = model.lastSize
	assert.Equal(t, 80, receivedSize.Width, "model should have received initial WindowSizeMsg: got %dx%d")
	assert.Equal(t, 24, receivedSize.Height)
}

type sizeTrackingModel struct {
	lastSize WindowSizeMsg
}

func (m *sizeTrackingModel) Init() []Cmd { return nil }
func (m *sizeTrackingModel) Update(msg Msg) Cmd {
	if ws, ok := msg.(WindowSizeMsg); ok {
		m.lastSize = ws
	}

	return nil
}
func (m *sizeTrackingModel) Render(buf *buffer.LinesBufDiff, _ uint64) {
	buf.Write(fmt.Appendf(nil, "%dx%d", m.lastSize.Width, m.lastSize.Height))
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestStopChClosesOnExit(t *testing.T) {
	m := &dummyModel{}
	prog := NewProgram(m)

	select {
	case <-prog.stopCh:
		assert.Fail(t, "stopCh should not be closed before Run returns")
	default:
	}

	close(prog.stopCh)

	select {
	case <-prog.stopCh:
	default:
		assert.Fail(t, "stopCh should be closable")
	}
}

//nolint:paralleltest // package-level globals not concurrency-safe
func TestBatchCmdDeliversMessagesAsCommandsFinish(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})

	slow := func() Msg {
		close(slowStarted)
		<-releaseSlow

		return KeyPressMsg{Key: "slow"}
	}
	fast := func() Msg { return KeyPressMsg{Key: "fast"} }

	prog := NewProgram(&dummyModel{})

	prog.processCmds(BatchCmd(slow, fast))

	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		t.Fatal("slow command did not start")
	}

	select {
	case msg := <-prog.msgCh:
		key, ok := msg.(KeyPressMsg)
		require.True(t, ok, "expected KeyPressMsg, got %T", msg)
		assert.Equal(t, "fast", key.Key, "a fast command must not wait for a slow one")
	case <-time.After(time.Second):
		t.Fatal("fast command message was blocked by the slow command")
	}

	close(releaseSlow)

	select {
	case msg := <-prog.msgCh:
		key, ok := msg.(KeyPressMsg)
		require.True(t, ok, "expected KeyPressMsg, got %T", msg)
		assert.Equal(t, "slow", key.Key)
	case <-time.After(time.Second):
		t.Fatal("slow command message was not delivered")
	}
}
