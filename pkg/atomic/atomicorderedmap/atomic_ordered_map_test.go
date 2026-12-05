package atomicorderedmap

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// orderedMapWithKeys assigns values 1, 2, ... in the supplied key order.
func orderedMapWithKeys(keys ...string) *AtomicOrderedMap[string, int] {
	orderedMap := New[string, int]()
	for idx, key := range keys {
		orderedMap.Set(key, idx+1)
	}

	return orderedMap
}

func TestNew(t *testing.T) {
	t.Parallel()

	orderedMap := New[string, int]()
	assert.NotNil(t, orderedMap, "New() returned nil")
	assert.Equal(t, 0, orderedMap.Len(), "new map should be empty")
}

func TestSetGetExists(t *testing.T) {
	t.Parallel()

	keys := []string{"a", "b", "c"}
	orderedMap := orderedMapWithKeys(keys...)

	for idx, key := range keys {
		val, ok := orderedMap.Get(key)
		assert.True(t, ok, "Get(%q) ok", key)
		assert.Equal(t, idx+1, val, "Get(%q) value", key)
	}

	_, ok := orderedMap.Get("d")
	assert.False(t, ok, "Get(d) should not be found")

	assert.True(t, orderedMap.Exists("a"), "Exists(a) should be true")
	assert.False(t, orderedMap.Exists("d"), "Exists(d) should be false")
}

func TestSetOverwrite(t *testing.T) {
	t.Parallel()

	orderedMap := New[string, int]()

	orderedMap.Set("a", 1)
	orderedMap.Set("a", 2)
	orderedMap.Set("a", 3)

	assert.Equal(t, 1, orderedMap.Len(), "Len()")

	val, ok := orderedMap.Get("a")
	assert.True(t, ok, "Get(a) ok")
	assert.Equal(t, 3, val, "Get(a) value after overwrite")

	assert.Equal(t, []Pair[string, int]{{Key: "a", Value: 3}}, orderedMap.Pairs(), "Pairs() after overwrite")
}

func TestDel(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c")
	orderedMap.Del("b")

	assert.Equal(t, 2, orderedMap.Len(), "Len() after Del")
	assert.False(t, orderedMap.Exists("b"), "Exists(b) after Del")
	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "c", Value: 3},
	}, orderedMap.Pairs(), "Pairs() after Del")
}

func TestDelNonExistent(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a")
	orderedMap.Del("nonexistent")

	assert.Equal(t, 1, orderedMap.Len(), "Len() after Del non-existent")
}

func TestDelIndexReordering(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c", "d")
	orderedMap.Del("b")

	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "c", Value: 3},
		{Key: "d", Value: 4},
	}, orderedMap.Pairs(), "Pairs() after Del shifts multiple entries")
}

func TestClear(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c")
	orderedMap.Clear()

	assert.Equal(t, 0, orderedMap.Len(), "Len() after Clear")
	assert.False(t, orderedMap.Exists("a"), "Exists(a) after Clear")
	assert.Empty(t, orderedMap.Pairs(), "Pairs() after Clear")
}

func TestPairs(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b")
	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "b", Value: 2},
	}, orderedMap.Pairs(), "Pairs() for two keys")

	nonLexicographicMap := orderedMapWithKeys("first", "second", "third", "fourth")
	assert.Equal(t, []Pair[string, int]{
		{Key: "first", Value: 1},
		{Key: "second", Value: 2},
		{Key: "third", Value: 3},
		{Key: "fourth", Value: 4},
	}, nonLexicographicMap.Pairs(), "Pairs() should keep non-lexicographic insertion order")
}

func TestRecords(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b")
	assert.Equal(t, map[string]int{"a": 1, "b": 2}, orderedMap.Records(), "Records()")
}

func TestLast(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c")
	pair, ok := orderedMap.Last()
	assert.True(t, ok, "Last() ok")
	assert.Equal(t, Pair[string, int]{Key: "c", Value: 3}, pair, "Last() pair")
}

func TestLastEmpty(t *testing.T) {
	t.Parallel()

	orderedMap := New[string, int]()

	pair, ok := orderedMap.Last()
	assert.False(t, ok, "Last() on empty map ok")
	assert.Equal(t, Pair[string, int]{}, pair, "Last() pair on empty map")
}

func TestDeleteFunc(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c", "d")
	orderedMap.DeleteFunc(func(_ string, value int) bool {
		return value%2 == 0
	})

	assert.Equal(t, 2, orderedMap.Len(), "Len() after DeleteFunc")
	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "c", Value: 3},
	}, orderedMap.Pairs(), "Pairs() after deleting even values")
}

func TestDeleteFuncAll(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b")
	orderedMap.DeleteFunc(func(string, int) bool {
		return true
	})

	assert.Equal(t, 0, orderedMap.Len(), "Len() after DeleteFunc(all)")
}

func TestNilSafety(t *testing.T) {
	t.Parallel()

	var nilMap *AtomicOrderedMap[string, int]

	assert.Equal(t, 0, nilMap.Len(), "nil.Len()")
	assert.Nil(t, nilMap.Pairs(), "nil.Pairs()")
	assert.Nil(t, nilMap.Records(), "nil.Records()")

	_, ok := nilMap.Last()
	assert.False(t, ok, "nil.Last() ok")

	nilMap.DeleteFunc(func(k string, v int) bool {
		return true
	})
}

func TestJSONMarshalUnmarshal(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b", "c")
	data, err := json.Marshal(orderedMap)
	require.NoError(t, err, "marshal error")

	restored := New[string, int]()
	require.NoError(t, json.Unmarshal(data, restored), "unmarshal error")

	expected := orderedMap.Pairs()
	assert.Equal(t, expected, restored.Pairs(), "unmarshaled pairs")
}

func TestJSONUnmarshalNil(t *testing.T) {
	t.Parallel()

	var nilMap *AtomicOrderedMap[string, int]

	data := `[{"key":"a","value":1}]`

	err := json.Unmarshal([]byte(data), nilMap)
	assert.Error(t, err, "UnmarshalJSON on nil should return error")
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	orderedMap := New[string, int]()

	var waitGroup sync.WaitGroup

	numWriters := 10
	numReaders := 10
	numOps := 100

	for writerID := range numWriters {
		waitGroup.Add(1)

		go func(wid int) {
			defer waitGroup.Done()

			for idx := range numOps {
				key := "key" + string(rune(wid%26+'a'))
				orderedMap.Set(key, idx)
			}
		}(writerID)
	}

	for range numReaders {
		waitGroup.Go(func() {
			for range numOps {
				_ = orderedMap.Exists("key")
				_, _ = orderedMap.Get("key")
				_ = orderedMap.Pairs()
				_ = orderedMap.Len()
			}
		})
	}

	waitGroup.Wait()
}

func TestDifferentTypes(t *testing.T) {
	t.Parallel()

	t.Run("int keys", func(t *testing.T) {
		t.Parallel()

		orderedMap := New[int, string]()
		orderedMap.Set(1, "one")
		orderedMap.Set(2, "two")

		val, ok := orderedMap.Get(1)
		assert.True(t, ok, "Get(1) ok")
		assert.Equal(t, "one", val, "Get(1) value")
	})

	t.Run("struct values", func(t *testing.T) {
		t.Parallel()

		type testStruct struct {
			Field string
		}

		orderedMap := New[string, testStruct]()
		orderedMap.Set("a", testStruct{Field: "value"})

		val, ok := orderedMap.Get("a")
		assert.True(t, ok, "Get(a) ok")
		assert.Equal(t, "value", val.Field, "Get(a).Field")
	})
}
