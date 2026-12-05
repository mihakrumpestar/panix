package atomicpointer

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testStruct struct {
	Name  string
	Value int
}

func TestNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		check func(*testing.T)
	}{
		{"int", assertNewZero[int]},
		{"string", assertNewZero[string]},
		{"struct", assertNewZero[testStruct]},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.check(t)
		})
	}
}

func assertNewZero[T any](t *testing.T) {
	t.Helper()

	ptr := New[T]()
	require.NotNil(t, ptr)
	val := ptr.Load()
	require.NotNil(t, val)

	var zero T
	assert.Equal(t, zero, *val)
}

func TestUpdate(t *testing.T) {
	t.Parallel()

	ptr := New[int]()
	for _, want := range []int{42, 100} {
		ptr.Update(func(val *int) { *val = want })
		assert.Equal(t, want, *ptr.Load())
	}
}

func TestUpdateStruct(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		nilStored bool
		want      testStruct
	}{
		{"initialized pointer", false, testStruct{Name: "test", Value: 99}},
		{"nil stored pointer", true, testStruct{Name: "from-nil", Value: 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ptr := New[testStruct]()
			if tt.nilStored {
				ptr.Pointer.Store(nil)
			}

			ptr.Update(func(val *testStruct) { *val = tt.want })
			assert.Equal(t, &tt.want, ptr.Load())
		})
	}
}

func TestUpdateConcurrent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		nilStored bool
	}{
		{"initialized pointer", false},
		{"nil stored pointer", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ptr := New[int]()
			if tt.nilStored {
				ptr.Pointer.Store(nil)
			}

			var wg sync.WaitGroup

			for range 1000 {
				wg.Go(func() {
					ptr.Update(func(val *int) { *val++ })
				})
			}

			wg.Wait()
			assert.Equal(t, 1000, *ptr.Load())
		})
	}
}

func TestClear(t *testing.T) {
	t.Parallel()

	ptr := New[int]()
	ptr.Update(func(val *int) { *val = 99 })
	assert.Equal(t, 99, *ptr.Load())

	ptr.Clear()
	assert.Equal(t, 0, *ptr.Load())
}

func TestMarshalJSON(t *testing.T) {
	t.Parallel()

	object := New[testStruct]()
	object.Update(func(val *testStruct) { *val = testStruct{Name: "hello", Value: 42} })

	nilStored := New[int]()
	nilStored.Pointer.Store(nil)

	tests := []struct {
		name        string
		marshal     func() ([]byte, error)
		want        string
		compareJSON bool
	}{
		{"non-nil value", object.MarshalJSON, `{"Name":"hello","Value":42}`, true},
		{"zero value", New[int]().MarshalJSON, "0", false},
		{"nil pointer returns null", nilStored.MarshalJSON, "null", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := tt.marshal()
			require.NoError(t, err)

			if tt.compareJSON {
				assert.JSONEq(t, tt.want, string(data))
			} else {
				assert.Equal(t, tt.want, string(data))
			}
		})
	}
}

func TestUnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    *testStruct
		wantErr bool
	}{
		{"valid json", `{"Name":"world","Value":7}`, &testStruct{Name: "world", Value: 7}, false},
		{"null", "null", nil, false},
		{"invalid json", `not json`, nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ptr := New[testStruct]()

			err := ptr.UnmarshalJSON([]byte(tt.input))
			if tt.wantErr {
				assert.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, ptr.Load())
		})
	}
}

func TestMarshalUnmarshalRoundtrip(t *testing.T) {
	t.Parallel()

	ptr := New[testStruct]()
	ptr.Update(func(val *testStruct) { *val = testStruct{Name: "roundtrip", Value: 123} })

	data, err := json.Marshal(ptr)
	require.NoError(t, err)

	restored := New[testStruct]()
	require.NoError(t, json.Unmarshal(data, restored))
	assert.Equal(t, &testStruct{Name: "roundtrip", Value: 123}, restored.Load())
}

func TestUpdateDoesNotModifyOriginal(t *testing.T) {
	t.Parallel()

	ptr := New[testStruct]()
	ptr.Update(func(val *testStruct) { *val = testStruct{Name: "original", Value: 1} })
	snapshot := ptr.Load()
	ptr.Update(func(val *testStruct) { *val = testStruct{Name: "modified", Value: 2} })

	assert.Equal(t, &testStruct{Name: "original", Value: 1}, snapshot)
	assert.Equal(t, &testStruct{Name: "modified", Value: 2}, ptr.Load())
}
