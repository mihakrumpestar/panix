package testutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/nixver"
)

// StubNixDetection supplies startup detection for direct dry-run workflow
// fixtures. Any attempt to launch the stub for an operation fails.
func StubNixDetection(t *testing.T) nixver.Info {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "nix")

	const (
		script         = "#!/bin/sh\n[ \"$*\" = --version ] || exit 99\nprintf '%s\\n' 'nix (Nix) 2.34.0'\n"
		executableMode = 0o700
	)

	// #nosec G306 -- the fixture must be executable.
	err := os.WriteFile(path, []byte(script), executableMode)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	info, err := nixver.Detect()
	if err != nil {
		t.Fatal(err)
	}

	return *info
}
