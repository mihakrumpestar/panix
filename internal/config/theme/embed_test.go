package theme

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuiltinJSONInvariants pins the embedded builtin/*.json as the source of
// truth: every file parses and validates, the set names exactly the 34 expected
// themes with panix present, and every theme survives a JSON round-trip.
func TestBuiltinJSONInvariants(t *testing.T) {
	t.Parallel()

	themes, err := loadEmbeddedThemes()
	require.NoError(t, err)
	assert.Equal(t, expectedBuiltinNames, slices.Sorted(maps.Keys(themes)))
	assert.Contains(t, themes, "panix")
	assert.Equal(t, new(false), themes["catppuccin-mocha"].Footer.HelpSelectedKey.Bold)
	assert.Equal(t, new(0), themes["panix"].PhaseStatus.Pill.PadY)
	assert.Nil(t, themes["catppuccin-mocha"].PhaseStatus.Pill.PadY, "omitted padding must still inherit")

	embedded := builtinThemes()
	require.Len(t, embedded, len(expectedBuiltinNames))

	for name, theme := range embedded {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, jsonx.Encode(theme, &buf))

			var decoded Theme
			require.NoError(t, jsonx.Decode(buf.Bytes(), &decoded))
			decoded = decoded.derive()
			assert.Equal(t, theme, decoded, "JSON round-trip equality")
		})
	}
}

// TestBuiltinThemeParity pins both the raw fields (including explicit false and
// zero) and the resolved themes from before the palette encoding changed.
func TestBuiltinThemeParity(t *testing.T) {
	t.Parallel()

	const want = "9fea5c8114e7b1d87aa7f9bc3b7be09d723d61c2ad140dae3e8ae19e520a8c88"

	registry := NewRegistry()

	var manifest bytes.Buffer

	for _, name := range registry.Names() {
		raw, ok := builtinTheme(name)
		require.True(t, ok)

		resolved, ok := registry.Build(name)
		require.True(t, ok)

		rawJSON, err := json.Marshal(raw)
		require.NoError(t, err)

		resolvedJSON, err := json.Marshal(resolved)
		require.NoError(t, err)

		fmt.Fprintf(&manifest, "THEME %s %x %x\n", name, sha256.Sum256(rawJSON), sha256.Sum256(resolvedJSON))
	}

	assert.Equal(t, want, fmt.Sprintf("%x", sha256.Sum256(manifest.Bytes())))
}

// TestBuiltinThemesAreDeepCopies proves every accessor hands out fresh backing
// memory: mutating a returned theme (including pointers and spinner frames) never
// corrupts the embedded cache.
func TestBuiltinThemesAreDeepCopies(t *testing.T) {
	t.Parallel()

	first := builtinThemes()
	first["panix"].Spinner.Frames[0] = "x"
	*first["panix"].Header.Title.Bold = false

	second := builtinThemes()
	assert.Equal(t, "⣾", second["panix"].Spinner.Frames[0], "frames must be cloned")
	assert.Equal(t, new(true), second["panix"].Header.Title.Bold, "pointers must be cloned")

	single, ok := builtinTheme("panix")
	require.True(t, ok)

	single.Spinner.Frames[0] = "y"

	assert.Equal(t, "⣾", defaultTheme().Spinner.Frames[0], "defaultTheme must be a deep copy")

	_, ok = builtinTheme("does-not-exist")
	assert.False(t, ok)
}
