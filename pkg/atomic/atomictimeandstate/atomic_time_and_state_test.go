package atomictimeandstate

import (
	"encoding/json/v2"
	"sync"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/pkg/jsonerror"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errTest          = errors.New("test error")
	errFirst         = errors.New("first")
	errSecond        = errors.New("second")
	errRoundTrip     = errors.New("round trip error")
	errConcurrent    = errors.New("concurrent error")
	errJSONErrorTest = errors.New("test")
)

func TestNew(t *testing.T) {
	t.Parallel()

	tas := New()
	require.NotNil(t, tas, "New() returned nil")

	loaded := tas.Load()
	require.NotNil(t, loaded, "Load() returned nil after New()")
	assert.False(t, loaded.HasStarted(), "new AtomicTimeAndState should not have started")
	assert.False(t, loaded.IsFinished(), "new AtomicTimeAndState should not be finished")
}

func TestTimeAndState_HasStarted(t *testing.T) {
	t.Parallel()

	tas := &TimeAndState{}
	assert.False(t, tas.HasStarted(), "zero TimeAndState should not have started")

	tas.StartTime = time.Now()
	assert.True(t, tas.HasStarted(), "TimeAndState with StartTime set should have started")
}

func TestTimeAndState_IsFinished(t *testing.T) {
	t.Parallel()

	tas := &TimeAndState{}
	assert.False(t, tas.IsFinished(), "zero TimeAndState should not be finished")

	tas.EndTime = time.Now()
	assert.True(t, tas.IsFinished(), "TimeAndState with EndTime set should be finished")
}

func TestTimeAndState_Duration(t *testing.T) {
	t.Parallel()

	tas := &TimeAndState{}
	_, err := tas.Duration()
	require.Error(t, err, "Duration() on unstarted timer should return error")

	tas.StartTime = time.Now()
	_, err = tas.Duration()
	require.Error(t, err, "Duration() on unfinished timer should return error")

	tas.EndTime = time.Now()
	tas.DurationCache = 5 * time.Second
	dur, err := tas.Duration()
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, dur, "Duration()")
}

func TestStartTimer(t *testing.T) {
	t.Parallel()

	tas := New()
	tas.StartTimer()

	loaded := tas.Load()
	assert.True(t, loaded.HasStarted(), "StartTimer() should set StartTime")
	assert.True(t, loaded.live, "StartTimer() should set live=true")

	firstStart := loaded.StartTime

	time.Sleep(1 * time.Millisecond)

	tas.StartTimer()

	assert.True(t, firstStart.Equal(tas.Load().StartTime), "StartTime changed on second StartTimer() call")
}

func newFinishedTimer(endErr error) *AtomicTimeAndState {
	tas := New()
	tas.StartTimer()
	tas.EndTimerWithError(endErr)

	return tas
}

func TestEndTimerWithError(t *testing.T) {
	t.Parallel()

	loaded := newFinishedTimer(errTest).Load()
	assert.True(t, loaded.IsFinished(), "EndTimerWithError() should set EndTime")
	assert.Positive(t, loaded.DurationCache, "EndTimerWithError() should set DurationCache > 0")
	require.NotNil(t, loaded.EndError, "EndTimerWithError() should set EndError")
	assert.Equal(t, errTest.Error(), loaded.EndError.Error(), "EndError.Error()")
}

func TestEndTimerWithErrorNil(t *testing.T) {
	t.Parallel()

	loaded := newFinishedTimer(nil).Load()
	assert.True(t, loaded.IsFinished(), "EndTimerWithError(nil) should still set EndTime")
	assert.Nil(t, loaded.EndError, "EndTimerWithError(nil) should set EndError to nil")
}

func TestEndTimerWithErrorIdempotent(t *testing.T) {
	t.Parallel()

	tas := newFinishedTimer(errFirst)
	before := tas.Load()
	firstEnd := before.EndTime
	firstErr := before.EndError.Error()

	time.Sleep(1 * time.Millisecond)

	tas.EndTimerWithError(errSecond)

	after := tas.Load()
	assert.True(t, firstEnd.Equal(after.EndTime), "EndTime changed on second EndTimerWithError() call")
	assert.Equal(t, firstErr, after.EndError.Error(), "EndError changed on second call")
}

func TestDurationOrElapsedTime(t *testing.T) {
	t.Parallel()

	tas := New()

	_, err := tas.DurationOrElapsedTime()
	require.Error(t, err, "DurationOrElapsedTime() on unstarted timer should return error")

	tas.StartTimer()

	dur, err := tas.DurationOrElapsedTime()
	require.NoError(t, err, "DurationOrElapsedTime() after StartTimer")
	assert.Positive(t, dur, "DurationOrElapsedTime() after StartTimer should be > 0")
}

func TestDurationOrElapsedTimeAfterEnd(t *testing.T) {
	t.Parallel()

	tas := newFinishedTimer(nil)
	dur, err := tas.DurationOrElapsedTime()
	require.NoError(t, err, "DurationOrElapsedTime() after EndTimer")

	assert.Equal(t, tas.Load().DurationCache, dur, "DurationOrElapsedTime()")
}

func TestDurationOrElapsedTimeNotLive(t *testing.T) {
	t.Parallel()

	tas := New()
	tas.StartTimer()

	tas.Update(func(t *TimeAndState) {
		t.live = false
		t.DurationCache = 3 * time.Second
	})

	dur, err := tas.DurationOrElapsedTime()
	require.NoError(t, err, "DurationOrElapsedTime() returned error")
	assert.Equal(t, 3*time.Second, dur, "DurationOrElapsedTime() (cached, not live)")
}

func TestMarshalJSON(t *testing.T) {
	t.Parallel()

	tas := New()
	tas.StartTimer()

	data, err := json.Marshal(tas)
	require.NoError(t, err, "MarshalJSON() error")

	var result map[string]any

	require.NoError(t, json.Unmarshal(data, &result), "unmarshal result error")

	assert.Contains(t, result, "startTime", "MarshalJSON() missing startTime field")
}

func TestTimeAndStateJSON(t *testing.T) {
	t.Parallel()

	var state TimeAndState

	// One nanosecond past the largest consecutive integer representable by float64.
	require.NoError(t, json.Unmarshal([]byte(`{"duration":9007199254740993,"endError":""}`), &state))
	assert.Equal(t, time.Duration(9_007_199_254_740_993), state.DurationCache)
	require.NotNil(t, state.EndError)

	data, err := json.Marshal(state)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"duration":9007199254740993`)
	assert.Contains(t, string(data), `"endError":""`)
}

func TestUnmarshalJSON(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		expectedErr string
	}{
		{name: "without end error"},
		{name: "with end error", expectedErr: "something went wrong"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			startTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			endTime := time.Date(2024, 1, 1, 0, 0, 5, 0, time.UTC)
			data := map[string]any{
				"startTime": startTime.Format(time.RFC3339Nano),
				"endTime":   endTime.Format(time.RFC3339Nano),
				"duration":  5_000_000_000,
			}

			if tt.expectedErr != "" {
				data["endError"] = tt.expectedErr
			}

			jsonData, err := json.Marshal(data)
			require.NoError(t, err, "marshal test data error")

			var tas AtomicTimeAndState

			require.NoError(t, json.Unmarshal(jsonData, &tas), "UnmarshalJSON() error")

			loaded := tas.Load()
			assert.Equal(t, 5*time.Second, loaded.DurationCache)
			assert.True(t, loaded.HasStarted(), "UnmarshalJSON() should set StartTime")
			assert.True(t, loaded.IsFinished(), "UnmarshalJSON() should set EndTime")

			if tt.expectedErr == "" {
				assert.Nil(t, loaded.EndError, "EndError without endError in JSON")
			} else {
				require.NotNil(t, loaded.EndError, "UnmarshalJSON() should set EndError")
				assert.Equal(t, tt.expectedErr, loaded.EndError.Error(), "EndError.Error()")
			}
		})
	}
}

func TestUnmarshalJSONNilReceiver(t *testing.T) {
	t.Parallel()

	var tas *AtomicTimeAndState

	err := json.Unmarshal([]byte(`{"startTime":"2024-01-01T00:00:00Z"}`), tas)
	assert.Error(t, err, "UnmarshalJSON on nil receiver should return error")
}

func TestJSONRoundTrip(t *testing.T) {
	t.Parallel()

	tas := newFinishedTimer(errRoundTrip)
	data, err := json.Marshal(tas)
	require.NoError(t, err, "MarshalJSON() error")

	tas2 := New()
	require.NoError(t, json.Unmarshal(data, tas2), "UnmarshalJSON() error")

	original := tas.Load()
	restored := tas2.Load()

	assert.Equal(t, original.DurationCache, restored.DurationCache, "DurationCache mismatch")

	require.NotNil(t, original.EndError, "original EndError should not be nil")
	require.NotNil(t, restored.EndError, "restored EndError should not be nil")
	assert.Equal(t, original.EndError.Error(), restored.EndError.Error(), "EndError mismatch")
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	tas := New()

	var waitGroup sync.WaitGroup

	numWriters := 10
	numOps := 100

	for writerID := range numWriters {
		waitGroup.Add(1)

		go func(wid int) {
			defer waitGroup.Done()

			for range numOps {
				switch wid % 3 {
				case 0:
					tas.StartTimer()
				case 1:
					tas.EndTimerWithError(errConcurrent)
				default:
					_, _ = tas.DurationOrElapsedTime()
				}
			}
		}(writerID)
	}

	for range numWriters {
		waitGroup.Go(func() {
			for range numOps {
				_ = tas.Load()
			}
		})
	}

	waitGroup.Wait()
}

func TestJSONErrorNew(t *testing.T) {
	t.Parallel()

	jsonErr := jsonerror.New(errJSONErrorTest)
	require.NotNil(t, jsonErr, "jsonerror.New(non-nil) returned nil")
	assert.Equal(t, errJSONErrorTest.Error(), jsonErr.Error(), "Error()")
}

func TestJSONErrorNewNil(t *testing.T) {
	t.Parallel()

	je := jsonerror.New(nil)
	assert.Nil(t, je, "jsonerror.New(nil) should return nil")
}

func newStartedState(finished bool, endErr error) *TimeAndState {
	tas := &TimeAndState{}
	tas.SetStarted(time.Now())

	if finished {
		tas.SetFinished(time.Now(), endErr)
	}

	return tas
}

func TestMarkRunning(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                string
		finished            bool
		expectedVersionBump uint64
	}{
		{name: "from finished", finished: true, expectedVersionBump: 1},
		{name: "already running"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tas := newStartedState(tt.finished, nil)
			require.Equal(t, tt.finished, tas.IsFinished(), "finish state before MarkRunning()")

			versionBefore := tas.StateVersion()

			tas.MarkRunning()

			assert.False(t, tas.IsFinished(), "finish state after MarkRunning()")
			assert.True(t, tas.EndTime.IsZero(), "EndTime after MarkRunning()")
			assert.Equal(t, versionBefore+tt.expectedVersionBump, tas.StateVersion(), "StateVersion after MarkRunning()")
		})
	}
}

func TestSyncFrom(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                string
		targetFinished      bool
		endErr              error
		otherFinished       bool
		expectedVersionBump uint64
	}{
		{name: "finished to running", targetFinished: true, endErr: errTest, expectedVersionBump: 1},
		{name: "both running"},
		{name: "both finished", targetFinished: true, otherFinished: true},
		{name: "running to finished", otherFinished: true, expectedVersionBump: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tas := newStartedState(tt.targetFinished, tt.endErr)
			require.Equal(t, tt.targetFinished, tas.IsFinished(), "target finish state before SyncFrom()")

			if tt.endErr != nil {
				require.NotNil(t, tas.EndError, "target EndError before SyncFrom()")
			}

			other := newStartedState(tt.otherFinished, nil)
			require.Equal(t, tt.otherFinished, other.IsFinished(), "source finish state before SyncFrom()")

			versionBefore := tas.StateVersion()

			tas.SyncFrom(other)

			assert.Equal(t, tt.otherFinished, tas.IsFinished(), "target finish state after SyncFrom()")

			if !tt.otherFinished {
				assert.True(t, tas.EndTime.IsZero(), "EndTime should be zero when the source is running")
			}

			assert.Nil(t, tas.EndError, "SyncFrom() should clear EndError when the source has none")
			assert.Equal(t, versionBefore+tt.expectedVersionBump, tas.StateVersion(), "StateVersion after SyncFrom()")
		})
	}
}
