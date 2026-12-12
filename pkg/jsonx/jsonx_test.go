package jsonx

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		wire  string
		want  string
		cause error
	}{
		{"wrong case", `{"ItemCount":1}`, `"ItemCount"`, json.ErrUnknownName},
		{"duplicate name", `{"itemCount":1,"itemCount":2}`, `"itemCount"`, jsontext.ErrDuplicateName},
		{"wrong type", `{"itemCount":"1"}`, "JSON string", nil},
		{"malformed", `{"itemCount":`, "unexpected", nil},
		{"second value", `{"itemCount":1} {}`, "after top-level value", nil},
		{"trailing garbage", `{"itemCount":1} !`, "after top-level value", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var value struct {
				ItemCount int `json:"itemCount"`
			}

			err := Decode([]byte(tt.wire), &value)
			require.ErrorContains(t, err, tt.want)

			if tt.cause != nil {
				require.ErrorIs(t, err, tt.cause)
			}
		})
	}
}

func TestDecodeNullClearsScalarAndPointer(t *testing.T) {
	t.Parallel()

	value := struct {
		Count int  `json:"count"`
		Limit *int `json:"limit"`
	}{Count: 1, Limit: new(2)}

	require.NoError(t, Decode([]byte(`{"count":null,"limit":null}`), &value))
	assert.Zero(t, value.Count)
	assert.Nil(t, value.Limit)
}

func TestEncodeReportFormat(t *testing.T) {
	t.Parallel()

	var data bytes.Buffer

	report := map[string]any{
		"nilSlice": []string(nil),
		"nilMap":   map[string]string(nil),
		"list":     []string{},
		"map":      map[string]string{},
		"escaped":  "<&>\u2028\u2029",
	}

	require.NoError(t, Encode(report, &data))

	const want = `{
  "escaped": "\u003c\u0026\u003e\u2028\u2029",
  "list": [],
  "map": {},
  "nilMap": null,
  "nilSlice": null
}
`

	assert.Equal(t, want, data.String()) //nolint:testifylint // Check exact spacing, order, escaping and trailing newline.
}
