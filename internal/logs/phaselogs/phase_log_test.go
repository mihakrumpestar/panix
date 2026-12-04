package phaselogs

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// TestNewCommand_DuplicateDescriptionsHaveDistinctXpaths reproduces issue #33:
// an activation followed by its automatic rollback activation uses the same
// description. Command xpaths are viewport identities, so a duplicate collapses
// both commands into one viewport and Ctrl+C/fullscreen read only the rollback.
func TestNewCommand_DuplicateDescriptionsHaveDistinctXpaths(t *testing.T) {
	t.Parallel()

	phaseXpath := xpath.New("flake0", "cfg0", "machine0", "activate")
	phaseLog := NewPhaseLog()

	failed := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"activate"}, 0)
	rollback := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"rollback"}, 0)

	require.Equal(t, "activate", failed.Description)
	require.Equal(t, "activate", rollback.Description)

	assert.NotEqual(t, failed.Xpath, rollback.Xpath, "command xpaths must be unique within a phase")
	assert.NotEqual(t, failed.LabelXpath, rollback.LabelXpath, "label xpaths must be unique")
	assert.NotEqual(t, failed.OutputXpath, rollback.OutputXpath, "output xpaths must be unique")
	assert.NotEqual(t, failed.ErrorXpath, rollback.ErrorXpath, "error xpaths must be unique")
}

func TestNewCommand_CommandsSharePhasePrefixAndStayOrdered(t *testing.T) {
	t.Parallel()

	phaseXpath := xpath.New("flake0", "cfg0", "machine0", "activate")
	phaseLog := NewPhaseLog()

	first := phaseLog.NewCommand(phaseXpath, "set profile", "setting profile", "set profile failed", []string{"nix"}, 0)
	second := phaseLog.NewCommand(phaseXpath, "activate", "activating", "activation failed", []string{"activate"}, 0)

	assert.Equal(t, phaseXpath.String()+"/0/set profile", first.Xpath.String())
	assert.Equal(t, phaseXpath.String()+"/1/activate", second.Xpath.String())
}

func TestPhaseLogCommandListWireAndReset(t *testing.T) {
	t.Parallel()

	phaseLog := NewPhaseLog()
	empty, err := json.Marshal(phaseLog.CommandLogs)
	require.NoError(t, err)
	assert.Equal(t, "[]", string(empty))

	phaseXpath := xpath.New("flake", "machine", "activate")
	phaseLog.NewCommand(phaseXpath, "activate", "", "", nil, 0)
	phaseLog.NewCommand(phaseXpath, "rollback", "", "", nil, 0)

	wire, err := json.Marshal(phaseLog)
	require.NoError(t, err)

	var restored PhaseLog

	require.NoError(t, json.Unmarshal(wire, &restored))
	require.Equal(t, 2, restored.CommandLogs.Length())
	last, ok := restored.CommandLogs.Last()
	require.True(t, ok)
	assert.Equal(t, "rollback", last.Description)
	restored.CommandLogs.ForEach(func(index int, cmd *command.CommandLog) bool {
		require.Zero(t, index, "ForEach should stop after false")
		assert.Equal(t, "activate", cmd.Description)

		return false
	})
	require.ErrorContains(t, json.Unmarshal([]byte(`{"command_logs":[false]}`), &restored), "unmarshal atomic slice")
	stillLast, ok := restored.CommandLogs.Last()
	require.True(t, ok)
	assert.Same(t, last, stillLast, "invalid JSON cannot replace existing logs")

	phaseLog.Clear()
	_, ok = phaseLog.CommandLogs.Last()
	assert.False(t, ok)

	next := phaseLog.NewCommand(phaseXpath, "activate", "", "", nil, 0)
	assert.Equal(t, phaseXpath.NewXpathWithAppend("0", "activate"), next.Xpath)
}

func TestPhaseLogLegacyEmptyCommandLists(t *testing.T) {
	t.Parallel()

	for _, wire := range []string{`{}`, `{"command_logs":null}`, `{"command_logs":[]}`} {
		var log PhaseLog

		require.NoError(t, json.Unmarshal([]byte(wire), &log))
		assert.Zero(t, log.CommandLogs.Length(), "%s", wire)
		assert.Equal(t, wire != `{"command_logs":[]}`, log.CommandLogs == nil, "%s", wire)
	}
}

func TestPhaseLogConcurrentAppendAndSnapshot(t *testing.T) {
	t.Parallel()

	const count = 32

	log := NewPhaseLog()
	phaseXpath := xpath.New("inspect")

	var writers sync.WaitGroup

	t.Cleanup(writers.Wait)

	for range count {
		writers.Go(func() {
			log.NewCommand(phaseXpath, "inspect", "", "", nil, 0)
		})
	}

	for range count {
		_, err := json.Marshal(log)
		require.NoError(t, err)
	}

	writers.Wait()
	assert.Equal(t, count, log.CommandLogs.Length())

	seen := make(map[string]bool, count)

	log.CommandLogs.ForEach(func(_ int, cmd *command.CommandLog) bool {
		seen[cmd.Xpath.String()] = true

		return true
	})
	assert.Len(t, seen, count)
}
