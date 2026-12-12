package atomictimeandstate

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"github.com/mihakrumpestar/panix/pkg/jsonerror"
	"github.com/pkg/errors"
)

type TimeAndState struct {
	StartTime     time.Time            `json:"startTime"`
	EndTime       time.Time            `json:"endTime"`
	DurationCache time.Duration        `json:"duration"`
	EndError      *jsonerror.JSONError `json:"endError,omitzero"`

	live         bool
	stateVersion uint64
}

// JSON v2 has no default for time.Duration. Record exact integer nanoseconds
// without changing the timer API or requiring options at every call site.
var (
	marshalDuration = json.MarshalToFunc(func(enc *jsontext.Encoder, duration time.Duration) error {
		return errors.Wrap(json.MarshalEncode(enc, duration.Nanoseconds()), "marshal duration")
	})
	unmarshalDuration = json.UnmarshalFromFunc(func(dec *jsontext.Decoder, duration *time.Duration) error {
		return errors.Wrap(json.UnmarshalDecode(dec, (*int64)(duration)), "unmarshal duration")
	})
)

func (tas *TimeAndState) MarshalJSONTo(enc *jsontext.Encoder) error {
	type fields TimeAndState

	marshalers := marshalDuration
	if inherited, _ := json.GetOption(enc.Options(), json.WithMarshalers); inherited != nil {
		marshalers = json.JoinMarshalers(marshalers, inherited)
	}

	return errors.Wrap(json.MarshalEncode(enc, (*fields)(tas), json.WithMarshalers(marshalers)), "marshal time and state")
}

func (tas *TimeAndState) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type fields TimeAndState

	unmarshalers := unmarshalDuration
	if inherited, _ := json.GetOption(dec.Options(), json.WithUnmarshalers); inherited != nil {
		unmarshalers = json.JoinUnmarshalers(unmarshalers, inherited)
	}

	return errors.Wrap(json.UnmarshalDecode(dec, (*fields)(tas), json.WithUnmarshalers(unmarshalers)), "unmarshal time and state")
}

func (tas *TimeAndState) HasStarted() bool {
	return !tas.StartTime.IsZero()
}

func (tas *TimeAndState) IsFinished() bool {
	return !tas.EndTime.IsZero()
}

func (tas *TimeAndState) Duration() (time.Duration, error) {
	if tas.StartTime.IsZero() {
		return 0, errors.New("timer has not started yet")
	}

	if tas.EndTime.IsZero() {
		return 0, errors.New("timer has not ended yet")
	}

	return tas.DurationCache, nil // Already calculated by EndTimerWithError
}

// SetStarted marks the timer as started and increments stateVersion.
func (tas *TimeAndState) SetStarted(startTime time.Time) {
	tas.StartTime = startTime
	tas.live = true
	tas.stateVersion++
}

// SetFinished marks the timer as finished, caches the duration, and increments stateVersion.
func (tas *TimeAndState) SetFinished(endTime time.Time, err error) {
	tas.DurationCache = endTime.Sub(tas.StartTime)
	tas.EndTime = endTime
	tas.EndError = jsonerror.New(err)
	tas.stateVersion++
}

// MarkFinished sets EndTime and bumps stateVersion, but only if not already finished.
// Unlike SetFinished, this does NOT overwrite DurationCache. The caller is
// responsible for setting the duration separately (e.g. via SetDuration).
func (tas *TimeAndState) MarkFinished() {
	if !tas.IsFinished() {
		tas.EndTime = time.Now()
		tas.stateVersion++
	}
}

// MarkRunning resets EndTime and bumps stateVersion to transition a finished
// entity back to running (e.g. after retry). No-op if already running.
func (tas *TimeAndState) MarkRunning() {
	if tas.IsFinished() {
		tas.EndTime = time.Time{}
		tas.stateVersion++
	}
}

// SetDuration replaces the cached duration without bumping stateVersion.
func (tas *TimeAndState) SetDuration(d time.Duration) {
	tas.DurationCache = d
}

// StateVersion returns a counter that increments on state transitions.
func (tas *TimeAndState) StateVersion() uint64 {
	return tas.stateVersion
}

// BumpVersion increments stateVersion unconditionally.
func (tas *TimeAndState) BumpVersion() {
	tas.stateVersion++
}

// Reset state and bump stateVersion.
func (tas *TimeAndState) Reset() {
	tas.StartTime = time.Time{}
	tas.EndTime = time.Time{}
	tas.DurationCache = 0
	tas.EndError = nil

	tas.stateVersion++
}

// SyncFrom copies duration and error from other, and applies any state
// transitions (started/finished/running) into tas, bumping stateVersion on change.
func (tas *TimeAndState) SyncFrom(other *TimeAndState) {
	tas.DurationCache = other.DurationCache
	tas.EndError = other.EndError

	if other.HasStarted() && !tas.HasStarted() {
		tas.SetStarted(time.Now())
	}

	// Backward transition: other is running but tas is finished (e.g. after retry).
	if other.HasStarted() && !other.IsFinished() && tas.IsFinished() {
		tas.MarkRunning()
	}

	if other.IsFinished() && !tas.IsFinished() {
		tas.MarkFinished()
	}
}
