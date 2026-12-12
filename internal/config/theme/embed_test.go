package theme

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/v2"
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

	require.Len(t, themes, len(expectedBuiltinNames))

	for name, theme := range themes {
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

// TestBuiltinThemeParity pins the raw and resolved built-in theme values,
// including explicit false and zero. The checksum also covers JSON field names.
func TestBuiltinThemeParity(t *testing.T) {
	t.Parallel()

	const want = "8f724544ae113ce9142ce74a4269fb98e57fb69381f4821aafcd6cbbc370edbb"

	embedded := mustEmbeddedThemes()
	registry := NewRegistry()

	var manifest bytes.Buffer

	for _, name := range registry.Names() {
		raw, ok := embedded[name]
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

func TestDefaultThemeIsIndependentFromRegistry(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	defaultCopy := DefaultTheme()
	require.NotNil(t, defaultCopy.Header.Title.Bold)

	defaultCopy.Spinner.Frames[0] = "x"
	*defaultCopy.Header.Title.Bold = false

	freshDefault := DefaultTheme()
	built, ok := registry.Build(DefaultName)
	require.True(t, ok)
	assert.Equal(t, "⣾", freshDefault.Spinner.Frames[0], "later defaults must own their frames")
	assert.Equal(t, new(true), freshDefault.Header.Title.Bold, "later defaults must own their pointers")
	assert.Equal(t, "⣾", built.Spinner.Frames[0], "default edits must not reach the registry")
	assert.Equal(t, new(true), built.Header.Title.Bold, "default edits must not reach the registry")
}
