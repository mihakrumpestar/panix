package ssh

import (
	"os"
	"sync"

	"github.com/pkg/errors"
)

// KnownHostsFile is the path to a known_hosts file used for SSH host key
// verification.
//
// An empty value tells panix to create a temporary file that it owns and
// removes after the workflow. A non-empty value is user-managed and is never
// removed by panix.
type KnownHostsFile string //nolint:recvcheck // Create and RemoveIfTemporary mutate; IsTemporary is read-only.

// autoKnownHostsFiles records exact paths Panix created, not directory
// prefixes. KnownHostsFile is a string and cannot carry ownership itself.
var autoKnownHostsFiles sync.Map //nolint:gochecknoglobals // process-wide ownership registry

// Create creates a temporary known_hosts file when the value is empty. A
// user-provided path is left untouched.
func (k *KnownHostsFile) Create() error {
	if k != nil && *k != "" {
		return nil
	}

	tmpFile, err := os.CreateTemp("", "panix-knownhosts-")
	if err != nil {
		return errors.Wrap(err, "failed to create temp known_hosts file")
	}

	err = tmpFile.Close()
	if err != nil {
		_ = os.Remove(tmpFile.Name())

		return errors.Wrap(err, "failed to close temp known_hosts file")
	}

	*k = KnownHostsFile(tmpFile.Name())
	autoKnownHostsFiles.Store(tmpFile.Name(), struct{}{})

	return nil
}

// IsTemporary reports whether panix created this exact file. It never infers
// ownership from the path, so user-supplied files are always preserved.
func (k KnownHostsFile) IsTemporary() bool {
	if k == "" {
		return false
	}

	_, owned := autoKnownHostsFiles.Load(string(k))

	return owned
}

// RemoveIfTemporary removes the file only when panix created it, then clears
// the value so a later Create can create and record a fresh temporary file.
func (k *KnownHostsFile) RemoveIfTemporary() {
	if k == nil || *k == "" {
		return
	}

	path := string(*k)

	_, owned := autoKnownHostsFiles.LoadAndDelete(path)
	if !owned {
		return
	}

	_ = os.Remove(path)

	*k = ""
}
