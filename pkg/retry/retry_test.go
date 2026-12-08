package retry

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTaskRetry(t *testing.T) {
	t.Parallel()

	require.NotNil(t, NewTaskRetry())
}

func TestWaitTriggered(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()
	ctx := context.Background()

	go func() {
		time.Sleep(5 * time.Millisecond)
		retry.Trigger()
	}()

	assert.NoError(t, retry.Wait(ctx))
}

func TestWaitContextErrors(t *testing.T) {
	t.Parallel()

	t.Run("canceled", func(t *testing.T) {
		t.Parallel()

		retry := NewTaskRetry()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		require.ErrorIs(t, retry.Wait(ctx), context.Canceled)
	})

	t.Run("deadline", func(t *testing.T) {
		t.Parallel()

		requireWaitDeadline(t, NewTaskRetry(), 5*time.Millisecond)
	})
}

func requireWaitDeadline(t *testing.T, retry *Retry, timeout time.Duration) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	require.ErrorIs(t, retry.Wait(ctx), context.DeadlineExceeded)
}

func TestTriggerWakesOneWaiter(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()
	ctx := context.Background()

	woken := make(chan error, 1)

	go func() {
		woken <- retry.Wait(ctx)
	}()

	time.Sleep(5 * time.Millisecond)
	retry.Trigger()

	select {
	case err := <-woken:
		require.NoError(t, err)
	case <-time.After(100 * time.Millisecond):
		assert.Fail(t, "waiter was not woken by Trigger")
	}
}

func TestWaitTriggerCycles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		cycles int
		delay  time.Duration
	}{
		{"multiple cycles", 3, 2 * time.Millisecond},
		{"wake then reset", 2, 5 * time.Millisecond},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			retry := NewTaskRetry()
			ctx := context.Background()

			for idx := range tt.cycles {
				done := make(chan error, 1)

				go func() {
					done <- retry.Wait(ctx)
				}()

				time.Sleep(tt.delay)
				retry.Trigger()
				assert.NoError(t, <-done, "cycle %d", idx+1)
			}
		})
	}
}

func TestTriggerWakesAllWaiters(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()
	ctx := context.Background()

	var wg sync.WaitGroup

	results := make([]error, 3)

	for idx := range results {
		wg.Go(func() {
			results[idx] = retry.Wait(ctx)
		})
	}

	time.Sleep(5 * time.Millisecond)
	retry.Trigger()

	wg.Wait()

	for i, err := range results {
		require.NoError(t, err, "wait goroutine %d", i)
	}

	requireWaitDeadline(t, retry, 10*time.Millisecond)
}

func TestConcurrentWaitAndTrigger(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()
	ctx := context.Background()

	var waitGroup sync.WaitGroup

	waitGroup.Go(func() {
		assert.NoError(t, retry.Wait(ctx))
	})

	time.Sleep(5 * time.Millisecond)
	retry.Trigger()

	waitGroup.Wait()
}

func TestConcurrentTriggerNoPanic(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()

	var waitGroup sync.WaitGroup

	for range 20 {
		waitGroup.Go(func() {
			defer func() {
				assert.Nil(t, recover())
			}()

			retry.Trigger()
		})
	}

	waitGroup.Wait()
}

func TestTriggerBeforeWaitIsNotQueued(t *testing.T) {
	t.Parallel()

	retry := NewTaskRetry()
	retry.Trigger()

	for range 2 {
		requireWaitDeadline(t, retry, 10*time.Millisecond)
	}
}
