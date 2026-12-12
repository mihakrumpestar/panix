package jsonerror

import (
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errTest         = errors.New("test error")
	errOther        = errors.New("other error")
	errStatic       = errors.New("static")
	errSpecialChars = errors.New(`message with "quotes" and \backslash\`)
)

func TestNewNil(t *testing.T) {
	t.Parallel()

	assert.Nil(t, New(nil))
}

func TestJSONError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    *JSONError
		wantErr  error
		wantText string
		wantJSON string
	}{
		{"wrapped error", New(errTest), errTest, "test error", `"test error"`},
		{"nil receiver", nil, nil, "", "null"},
		{"nil inner error", &JSONError{err: nil}, nil, "", "null"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.wantErr == nil {
				require.NoError(t, tt.input.Err())
			} else {
				require.NotNil(t, tt.input)

				inner := tt.input.Err()
				require.ErrorIs(t, inner, tt.wantErr)
				assert.Equal(t, tt.wantText, inner.Error())
			}

			assert.Equal(t, tt.wantText, tt.input.Error())
			data, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.wantJSON, string(data))
		})
	}
}

func TestUnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		target   *JSONError
		wantText string
		invalid  bool
	}{
		{"error message", `"something went wrong"`, &JSONError{}, "something went wrong", false},
		{"null clears existing error", "null", New(errTest), "", false},
		{"invalid number", `123`, &JSONError{}, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := json.Unmarshal([]byte(tt.input), tt.target)
			if tt.invalid {
				assert.Error(t, err)

				return
			}

			require.NoError(t, err)

			inner := tt.target.Err()
			if tt.wantText == "" {
				assert.NoError(t, inner)

				return
			}

			require.Error(t, inner)
			assert.Equal(t, tt.wantText, inner.Error())
		})
	}
}

func TestJSONRoundTrip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		original *JSONError
		restored *JSONError
	}{
		{"error", New(errOther), &JSONError{}},
		{"null clears existing error", nil, New(errStatic)},
		{"special characters", New(errSpecialChars), &JSONError{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := json.Marshal(tt.original)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, tt.restored))

			if tt.original == nil {
				assert.Equal(t, "null", string(data))
				assert.NoError(t, tt.restored.Err())
			} else {
				assert.Equal(t, tt.original.Error(), tt.restored.Error())
			}
		})
	}
}
