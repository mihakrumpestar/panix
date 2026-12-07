package activate

import (
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Existing commands resolve to an absolute path, missing ones fail with
// the not-found message, absolute input passes through untouched.
func TestResolveCommandPath_RealResolution(t *testing.T) {
	t.Parallel()

	exc, _ := realActivation(t, newActivateMachine(t, true))

	resolved, err := resolveCommandPath(exc, "sh", "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(resolved, "/"), "existing command must resolve to an absolute path, got %q", resolved)

	passed, err := resolveCommandPath(exc, "/usr/bin/special-install", "PATH=")
	require.NoError(t, err)
	assert.Equal(t, "/usr/bin/special-install", passed)

	_, err = resolveCommandPath(exc, "panix-definitely-not-a-command", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found on PATH on the target")
}

// Dry run previews the bare command name and runs no probe.
func TestResolveCommandPath_DryRunKeepsBareName(t *testing.T) {
	t.Parallel()

	exc, _ := testutil.NewDryRunExecutioner(t, newActivateMachine(t, true), phase.Activate)

	resolved, err := resolveCommandPath(exc, "nixos-install", "PATH="+t.TempDir())
	require.NoError(t, err)
	assert.Equal(t, "nixos-install", resolved)
}
