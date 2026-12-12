package atomicorderedmap

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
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

func TestFromPairs(t *testing.T) {
	t.Parallel()

	assert.NotNil(t, FromPairs[bool, int]())

	pairs := []Pair[bool, int]{
		{Key: true, Value: 1},
		{Key: false, Value: 2},
		{Key: true, Value: 3},
	}
	orderedMap := FromPairs(pairs...)
	pairs[0].Value = 10

	assert.Equal(t, []Pair[bool, int]{
		{Key: true, Value: 3},
		{Key: false, Value: 2},
	}, orderedMap.Pairs())
}

func TestFromSortedMap(t *testing.T) {
	t.Parallel()

	assert.Nil(t, FromSortedMap[string, int](nil))

	empty := FromSortedMap(map[string]int{})
	require.NotNil(t, empty)
	assert.Equal(t, []Pair[string, int]{}, empty.Pairs())

	orderedMap := FromSortedMap(map[string]int{"b": 3, "2": 2, "10": 1})
	assert.Equal(t, []Pair[string, int]{
		{Key: "10", Value: 1},
		{Key: "2", Value: 2},
		{Key: "b", Value: 3},
	}, orderedMap.Pairs())

	value, found := orderedMap.Get("10")
	assert.True(t, found)
	assert.Equal(t, 1, value)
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

	value, found := orderedMap.Get("d")
	assert.True(t, found)
	assert.Equal(t, 4, value)

	orderedMap.Set("c", 30)
	orderedMap.Del("d")
	orderedMap.Set("b", 20)
	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "c", Value: 30},
		{Key: "b", Value: 20},
	}, orderedMap.Pairs())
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

func TestAll(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("c", "a", "b")

	var visited []Pair[string, int]

	for key, value := range orderedMap.All {
		visited = append(visited, Pair[string, int]{Key: key, Value: value})
		if key == "a" {
			break
		}
	}

	assert.Equal(t, []Pair[string, int]{
		{Key: "c", Value: 1},
		{Key: "a", Value: 2},
	}, visited)
}

func TestRecords(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b")
	assert.Equal(t, map[string]int{"a": 1, "b": 2}, orderedMap.Records(), "Records()")
}

func TestReadCopies(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("a", "b")
	pairs := orderedMap.Pairs()
	records := orderedMap.Records()

	pairs[0].Value = 10
	records["a"] = 20
	value, found := orderedMap.Get("a")
	assert.True(t, found)
	assert.Equal(t, 1, value)

	orderedMap.Set("b", 30)
	assert.Equal(t, Pair[string, int]{Key: "b", Value: 2}, pairs[1])
	assert.Equal(t, 2, records["b"])
}

func TestZeroValue(t *testing.T) {
	t.Parallel()

	var orderedMap AtomicOrderedMap[string, int]

	assert.Equal(t, []Pair[string, int]{}, orderedMap.Pairs())
	assert.Equal(t, map[string]int{}, orderedMap.Records())

	value, found := orderedMap.Get("missing")
	assert.Zero(t, value)
	assert.False(t, found)

	orderedMap.Set("present", 0)
	value, found = orderedMap.Get("present")
	assert.Zero(t, value)
	assert.True(t, found)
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

	value, found := orderedMap.Get("c")
	assert.True(t, found)
	assert.Equal(t, 3, value)
	assert.False(t, orderedMap.Exists("b"))
	assert.False(t, orderedMap.Exists("d"))

	orderedMap.Set("c", 30)
	orderedMap.Del("c")
	orderedMap.Set("d", 40)
	assert.Equal(t, []Pair[string, int]{
		{Key: "a", Value: 1},
		{Key: "d", Value: 40},
	}, orderedMap.Pairs())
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

	value, found := nilMap.Get("missing")
	assert.Zero(t, value)
	assert.False(t, found)
	assert.False(t, nilMap.Exists("missing"))
	assert.Equal(t, 0, nilMap.Len(), "nil.Len()")
	assert.Nil(t, nilMap.Pairs(), "nil.Pairs()")
	assert.Nil(t, nilMap.Records(), "nil.Records()")
	assert.True(t, nilMap.ForEach(nil), "nil.ForEach()")

	for range nilMap.All {
		assert.Fail(t, "nil.All must not yield")
	}

	_, ok := nilMap.Last()
	assert.False(t, ok, "nil.Last() ok")

	nilMap.DeleteFunc(func(k string, v int) bool {
		return true
	})
}

func dictPairs(dict *Dict[int]) []Pair[string, int] {
	var pairs []Pair[string, int]

	for name, value := range dict.All {
		pairs = append(pairs, Pair[string, int]{Key: name, Value: value})
	}

	return pairs
}

func TestDictFromPairsAndSet(t *testing.T) {
	t.Parallel()

	dict := DictFromPairs(Pair[string, int]{Key: "z", Value: 1}, Pair[string, int]{Key: "A", Value: 2})
	dict.Set("z", 3)
	dict.Set("a", 4)

	assert.Equal(t, 3, dict.Len())
	assert.Equal(t, []Pair[string, int]{
		{Key: "z", Value: 3},
		{Key: "A", Value: 2},
		{Key: "a", Value: 4},
	}, dictPairs(dict))
}

func TestDictFromMap(t *testing.T) {
	t.Parallel()

	assert.Nil(t, DictFromMap[int](nil))

	empty := DictFromMap(map[string]int{})
	require.NotNil(t, empty)
	assert.Equal(t, map[string]int{}, empty.Records())

	dict := DictFromMap(map[string]int{"b": 3, "2": 2, "10": 1})
	assert.Equal(t, []Pair[string, int]{
		{Key: "10", Value: 1},
		{Key: "2", Value: 2},
		{Key: "b", Value: 3},
	}, dictPairs(dict))
}

func TestDictNilReads(t *testing.T) {
	t.Parallel()

	var dict *Dict[int]

	value, found := dict.Get("missing")
	assert.Zero(t, value)
	assert.False(t, found)
	assert.Zero(t, dict.Len())
	assert.Nil(t, dict.Records())

	for range dict.All {
		assert.Fail(t, "nil.All must not yield")
	}
}

func TestDictJSONMarshal(t *testing.T) {
	t.Parallel()

	pairs := []Pair[string, int]{
		{Key: "z", Value: 1},
		{Key: "a", Value: 2},
		{Key: "A", Value: 3},
	}
	dict := DictFromPairs(pairs...)
	data, err := json.Marshal(dict)
	require.NoError(t, err)
	assert.JSONEq(t, `{"z":1,"a":2,"A":3}`, string(data))

	assert.Equal(t, pairs, dictPairs(dict), "marshaling must not reorder the receiver")
}

func TestDictJSONInheritsEncoderOptions(t *testing.T) {
	t.Parallel()

	dict := DictFromMap(map[string]int{"count": 42})
	data, err := json.Marshal(dict, json.StringifyNumbers(true))
	require.NoError(t, err)
	assert.JSONEq(t, `{"count":"42"}`, string(data))
}

func TestDictJSONUnmarshalSortsAndChecksDuplicateNames(t *testing.T) {
	t.Parallel()

	dict := NewDictWithCap[int](1)
	dict.Set("old", 1)

	input := []byte(`{"z":1,"a":2,"A":3," z":4,"\u0061":5}`)
	require.ErrorIs(t, json.Unmarshal(input, dict), jsontext.ErrDuplicateName)
	assert.Equal(t, map[string]int{"old": 1}, dict.Records())

	require.NoError(t, json.Unmarshal(input, dict, jsontext.AllowDuplicateNames(true)))

	assert.Equal(t, []Pair[string, int]{
		{Key: " z", Value: 4},
		{Key: "A", Value: 3},
		{Key: "a", Value: 5},
		{Key: "z", Value: 1},
	}, dictPairs(dict))

	value, found := dict.Get("a")
	assert.True(t, found)
	assert.Equal(t, 5, value)

	_, found = dict.Get("old")
	assert.False(t, found)
}

func TestDictJSONInheritsDecoderOptions(t *testing.T) {
	t.Parallel()

	type entry struct {
		Value int `json:"value"`
	}

	original := map[string]entry{"old": {Value: 1}}
	dict := DictFromMap(original)
	input := []byte(`{"new":{"value":2,"typo":true}}`)

	err := json.Unmarshal(input, dict, json.RejectUnknownMembers(true))
	require.ErrorIs(t, err, json.ErrUnknownName)
	assert.NotContains(t, err.Error(), "unmarshal dict")
	assert.Equal(t, original, dict.Records())

	require.NoError(t, json.Unmarshal(input, dict))
	assert.Equal(t, map[string]entry{"new": {Value: 2}}, dict.Records())
}

func TestDictJSONFailedDecodeDoesNotMutate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{name: "pair array", input: `[{"key":"a","value":2}]`},
		{name: "empty array", input: `[]`},
		{name: "invalid field type", input: `{"new":2,"invalid":"not an int"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pairs := []Pair[string, int]{
				{Key: "z", Value: 1},
				{Key: "a", Value: 2},
			}
			dict := DictFromPairs(pairs...)
			require.Error(t, json.Unmarshal([]byte(tt.input), dict))
			assert.Equal(t, pairs, dictPairs(dict))
		})
	}
}

func TestDictJSONNilAndEmpty(t *testing.T) {
	t.Parallel()

	body := struct {
		Entries *Dict[int] `json:"entries"`
	}{Entries: DictFromPairs(Pair[string, int]{Key: "a", Value: 1})}
	require.NoError(t, json.Unmarshal([]byte(`{"entries":null}`), &body))
	assert.Nil(t, body.Entries)

	data, err := json.Marshal(body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"entries":null}`, string(data))

	require.NoError(t, json.Unmarshal([]byte(`{"entries":{}}`), &body))
	require.NotNil(t, body.Entries)
	assert.Equal(t, map[string]int{}, body.Entries.Records())

	data, err = json.Marshal(body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"entries":{}}`, string(data))
}

func TestJSONStringPairCodec(t *testing.T) {
	t.Parallel()

	orderedMap := orderedMapWithKeys("old")
	input := `[{"key":"z","value":2},{"key":"a","value":1},{"key":"z","value":3}]`
	require.NoError(t, json.Unmarshal([]byte(input), orderedMap))

	data, err := json.Marshal(orderedMap)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"key":"z","value":3},{"key":"a","value":1}]`, string(data))
	assert.Error(t, json.Unmarshal([]byte(`{"a":1}`), orderedMap))
}

func TestJSONNonStringPairCodec(t *testing.T) {
	t.Parallel()

	orderedMap := FromPairs(Pair[int, int]{Key: -1, Value: 1})
	input := `[{"key":2,"value":2},{"key":1,"value":1},{"key":2,"value":3}]`
	require.NoError(t, json.Unmarshal([]byte(input), orderedMap))

	data, err := json.Marshal(orderedMap)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"key":2,"value":3},{"key":1,"value":1}]`, string(data))
	assert.Error(t, json.Unmarshal([]byte(`{"1":1}`), orderedMap))
}

func TestJSONUnmarshalNil(t *testing.T) {
	t.Parallel()

	var nilMap *AtomicOrderedMap[string, int]

	err := nilMap.UnmarshalJSONFrom(jsontext.NewDecoder(strings.NewReader(`[{"key":"a","value":1}]`)))
	assert.ErrorIs(t, err, ErrAtomicOrderedMapNil)
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	orderedMap := New[int, int]()

	var waitGroup sync.WaitGroup

	numWriters := 10
	numReaders := 10
	numOps := 100

	for writerID := range numWriters {
		waitGroup.Go(func() {
			for idx := range numOps {
				if idx%2 == 0 {
					orderedMap.Del(writerID)
				}

				orderedMap.Set(writerID, idx)
			}
		})
	}

	for range numReaders {
		waitGroup.Go(func() {
			for range numOps {
				_ = orderedMap.Exists(0)
				_, _ = orderedMap.Get(0)
				_ = orderedMap.Pairs()
				_ = orderedMap.Len()

				for _, value := range orderedMap.All {
					if value == 0 {
						break
					}
				}
			}
		})
	}

	waitGroup.Wait()
}

func TestDictConcurrentJSON(t *testing.T) {
	t.Parallel()

	dict := NewDict[int]()

	var waitGroup sync.WaitGroup

	const numOps = 100

	waitGroup.Go(func() {
		for range numOps {
			assert.NoError(t, json.Unmarshal([]byte(`{"z":1,"a":2}`), dict))
		}
	})

	waitGroup.Go(func() {
		for idx := range numOps {
			dict.Set("mutable", idx)
		}
	})

	defer waitGroup.Wait()

	for range numOps {
		_, err := json.Marshal(dict)
		require.NoError(t, err)

		_, _ = dict.Get("a")
	}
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
