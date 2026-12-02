// Package panix exposes metadata embedded from the Panix checkout.
package panix

import _ "embed"

//go:embed flake.lock
var flakeLock string

// FlakeLock returns the root flake lock shipped with this build.
func FlakeLock() string {
	return flakeLock
}
