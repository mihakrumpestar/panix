package atomictimeandstate

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/pkg/errors"
)

// AtomicTimeAndState is a wrapper around atomicpointer.AtomicPointer for easier access.
type AtomicTimeAndState struct {
	*atomicpointer.AtomicPointer[TimeAndState]
}

func New() *AtomicTimeAndState {
	tas := atomicpointer.New[TimeAndState]()
	tas.Store(&TimeAndState{live: true})

	return &AtomicTimeAndState{tas}
}

func (tas *AtomicTimeAndState) StartTimer() {
	if !tas.Load().StartTime.IsZero() {
		return
	}

	timeNow := time.Now()

	tas.Update(func(t *TimeAndState) {
		t.SetStarted(timeNow)
	})
}

func (tas *AtomicTimeAndState) EndTimerWithError(err error) {
	if tas.Load().IsFinished() {
		return
	}

	timeNow := time.Now()

	tas.Update(func(t *TimeAndState) {
		t.SetFinished(timeNow, err)
	})
}

// StateVersion returns a counter that increments on state transitions
// (start, end). Used to invalidate display caches without bumping on
// every duration tick.
func (tas *AtomicTimeAndState) StateVersion() uint64 {
	return tas.Load().StateVersion()
}

func (tas *AtomicTimeAndState) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if tas.AtomicPointer == nil {
		tas.AtomicPointer = atomicpointer.New[TimeAndState]()
	}

	return errors.Wrap(json.UnmarshalDecode(dec, tas.AtomicPointer), "unmarshal time and state")
}

func (tas *AtomicTimeAndState) DurationOrElapsedTime() (time.Duration, error) {
	tasI := tas.Load()

	if tasI.StartTime.IsZero() {
		return 0, errors.New("timer has not started yet")
	}

	if !tasI.EndTime.IsZero() {
		return tasI.DurationCache, nil
	}

	if !tasI.live {
		return tasI.DurationCache, nil
	}

	durationCache := time.Since(tasI.StartTime)

	// Only replace the running snapshot we measured, so a concurrent end
	// keeps the finished duration.
	updated := *tasI
	updated.DurationCache = durationCache
	tas.CompareAndSwap(tasI, &updated)

	return durationCache, nil
}
