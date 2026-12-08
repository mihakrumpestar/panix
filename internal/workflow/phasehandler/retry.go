package phasehandler

import "github.com/pkg/errors"

type nonRetryableError struct {
	error
}

func (e *nonRetryableError) Unwrap() error { return e.error }

// NoRetry marks a phase failure that must not replay the whole phase. A nil
// error stays nil.
func NoRetry(err error) error {
	if err == nil {
		return nil
	}

	return &nonRetryableError{err}
}

// IsNonRetryable reports whether the phase error chain forbids replay.
func IsNonRetryable(err error) bool {
	var failure *nonRetryableError

	return errors.As(err, &failure)
}
