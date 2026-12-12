package attributes

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/nix/config"
)

func TestFileMode_String_IsOctal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode FileMode
		want string
	}{
		{"explicit mode", 0o600, "0600"},
		{"zero falls back to default", 0, "0700"},
		{"group read", 0o640, "0640"},
		{"owner rwx", 0o755, "0755"},
		{"other execute", 0o0001, "0001"},
		{"sticky", 0o1777, "1777"},
		{"setuid", 0o4755, "4755"},
		{"maximum mode", 0o7777, "7777"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.mode.String())
		})
	}
}

func TestFileMode_StatString_IsUnpadded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		mode FileMode
		want string
	}{
		{0o600, "600"},
		{0, "700"},
		{0o1777, "1777"},
		{0o7777, "7777"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.mode.StatString())
		})
	}
}

// TestDefaultCurlFlags_DoNotResume pins the built-in curl flags: redirects must be
// followed, and a resumed download must never be a default, because an installer
// fetched with a resume would append to a truncated file.
func TestDefaultCurlFlags_DoNotResume(t *testing.T) {
	t.Parallel()

	var defaults struct {
		Curl NixConfig `json:"curl"`
	}

	require.NoError(t, json.Unmarshal([]byte(nixconfig.CommandDefaultsJSON()), &defaults))
	flags := defaults.Curl.CurlDefaultFlags

	require.Equal(t, []string{"--fail", "-#", "-L"}, flags)
	assert.Contains(t, flags, "-L", "curl must keep following redirects")

	for _, flag := range flags {
		assert.NotContains(t, flag, "-C", "resume flag must not be a default: %q", flag)
		assert.NotEqual(t, "--continue", flag, "resume flag must not be a default")
		assert.NotEqual(t, "--continue-at", flag, "resume flag must not be a default")
	}
}
