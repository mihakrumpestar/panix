package theme

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpinnerIntervalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
		want time.Duration
	}{
		{name: "duration string", data: `"120ms"`, want: 120 * time.Millisecond},
		{name: "nanoseconds", data: `120000000`, want: 120 * time.Millisecond},
		{name: "exact large integer", data: `9223372036854775807`, want: math.MaxInt64},
		{name: "null clears the value", data: `null`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			interval := SpinnerInterval(time.Second)
			require.NoError(t, json.Unmarshal([]byte(tt.data), &interval))
			assert.Equal(t, tt.want, interval.Duration())

			encoded, err := json.Marshal(interval)
			require.NoError(t, err)

			expected, err := json.Marshal(tt.want)
			require.NoError(t, err)
			assert.Equal(t, expected, encoded, "the wire format is integer nanoseconds")
		})
	}
}

func TestSpinnerIntervalRejectsInvalidJSONValue(t *testing.T) {
	t.Parallel()

	for _, input := range []string{`"banana"`, `"120"`, `1.5`, `9223372036854775808`, `true`, `{}`, `[]`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()

			var interval SpinnerInterval

			require.Error(t, json.Unmarshal([]byte(input), &interval))
		})
	}
}
