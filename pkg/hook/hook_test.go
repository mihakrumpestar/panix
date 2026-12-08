package hook

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewHook(t *testing.T) {
	t.Parallel()

	hook := NewHook()
	require.NotNil(t, hook)
	require.NotNil(t, hook.WaitForUpdate())
}

func TestSignal(t *testing.T) {
	t.Parallel()

	hook := NewHook()
	requireNoUpdate(t, hook.WaitForUpdate(), "channel should not receive before Signal()")

	hook.Signal()
	receiveUpdate(t, hook.WaitForUpdate(), 100*time.Millisecond)
}

func TestUpdatesAfterActions(t *testing.T) {
	t.Parallel()

	signal, closeHook := (*Hook).Signal, (*Hook).Close

	tests := []struct {
		name     string
		actions  []func(*Hook)
		wantOpen bool
	}{
		{"buffered signal", []func(*Hook){signal, signal}, true},
		{"close", []func(*Hook){closeHook}, false},
		{"double close", []func(*Hook){closeHook, closeHook}, false},
		{"signal after close", []func(*Hook){closeHook, signal, signal}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			hook := NewHook()

			for _, action := range tt.actions {
				action(hook)
			}

			assert.Equal(t, tt.wantOpen, receiveUpdate(t, hook.WaitForUpdate(), 100*time.Millisecond))
		})
	}
}

func TestMultipleWaiters(t *testing.T) {
	t.Parallel()

	hook := NewHook()

	var wg sync.WaitGroup

	for range 10 {
		wg.Go(func() {
			select {
			case <-hook.WaitForUpdate():
			case <-time.After(time.Second):
			}
		})
	}

	time.Sleep(10 * time.Millisecond)
	hook.Signal()
	wg.Wait()
}

func TestConcurrentSignalAndClose(t *testing.T) {
	t.Parallel()

	hook := NewHook()

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 100 {
			hook.Signal()
		}
	})

	wg.Go(func() {
		for range 100 {
			hook.Close()
		}
	})

	wg.Wait()
}

func TestSignalOnlyNotifiesOnce(t *testing.T) {
	t.Parallel()

	hook := NewHook()
	ch := hook.WaitForUpdate()
	hook.Signal()

	assert.True(t, receiveUpdate(t, ch, time.Second))
	requireNoUpdate(t, ch, "should not receive again on same channel")
}

func receiveUpdate(t *testing.T, ch <-chan struct{}, timeout time.Duration) bool {
	t.Helper()

	select {
	case _, open := <-ch:
		return open
	case <-time.After(timeout):
		require.FailNow(t, "timed out waiting for notification")

		return false
	}
}

func requireNoUpdate(t *testing.T, ch <-chan struct{}, message string) {
	t.Helper()

	select {
	case <-ch:
		require.FailNow(t, message)
	default:
	}
}

func TestConcurrentWaitAndSignal(t *testing.T) {
	t.Parallel()

	var wg sync.WaitGroup
	wg.Go(func() { NewHook().WaitForUpdate() })
	wg.Go(func() { NewHook().Signal() })

	wg.Wait()
}
