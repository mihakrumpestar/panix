package phaseops

import (
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
)

// OnResult parses a successful command and publishes its value before the
// command log finishes. A dry run publishes the explicit stand-in instead.
func OnResult[T any](dryRun T, parse func(*command.CommandLog) (T, error), publish func(T)) executioner.ExecOption {
	success := executioner.OnSuccess(func(log *command.CommandLog) error {
		value, err := parse(log)
		if err == nil {
			publish(value)
		}

		return err
	})
	preview := executioner.OnDryRun(func() { publish(dryRun) })

	return func(opts *executioner.ExecOptions) {
		success(opts)
		preview(opts)
	}
}

// CaptureResult is OnResult for a value needed by the caller after Exec returns.
func CaptureResult[T any](result *T, dryRun T, parse func(*command.CommandLog) (T, error)) executioner.ExecOption {
	return OnResult(dryRun, parse, func(value T) { *result = value })
}
