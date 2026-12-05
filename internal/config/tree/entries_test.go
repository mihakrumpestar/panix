package tree

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntriesRoundTripInWireOrder(t *testing.T) {
	t.Parallel()

	const wire = `[
		{"key":"zulu","value":[{"key":"second","value":2},{"key":"first","value":1}]},
		{"key":"empty","value":[]},
		{"key":"absent","value":null}
	]`

	var entries Entries[Entries[int]]

	require.NoError(t, json.Unmarshal([]byte(wire), &entries))
	nested, ok := entries.Get("zulu")
	require.True(t, ok)

	value, ok := nested.Get("first")
	require.True(t, ok)
	assert.Equal(t, 1, value)

	_, ok = nested.Get("First")
	assert.False(t, ok, "lookup uses the exact key")

	encoded, err := json.Marshal(entries)
	require.NoError(t, err)
	assert.JSONEq(t, wire, string(encoded), "pair order and null vs empty groups must survive a round trip")
}
