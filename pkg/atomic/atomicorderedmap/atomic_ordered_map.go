package atomicorderedmap

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"sync"

	"github.com/pkg/errors"
)

var (
	ErrAtomicOrderedMapNil = errors.New("OrderedMap.UnmarshalJSONFrom: nil receiver")
)

type Pair[K comparable, V any] struct {
	Key   K `json:"key"`
	Value V `json:"value"`
}

type AtomicOrderedMap[K comparable, V any] struct {
	mu    sync.RWMutex
	pairs []Pair[K, V]
	index map[K]int
}

func New[K comparable, V any]() *AtomicOrderedMap[K, V] {
	return NewWithCap[K, V](0)
}

// NewWithCap creates a new AtomicOrderedMap with pre-allocated capacity.
// Use when the approximate size is known to avoid incremental map growth.
func NewWithCap[K comparable, V any](n int) *AtomicOrderedMap[K, V] {
	return &AtomicOrderedMap[K, V]{
		pairs: make([]Pair[K, V], 0, n),
		index: make(map[K]int, n),
	}
}

// FromPairs inserts pairs in the supplied order. Repeated keys keep their
// first position and take their last value.
func FromPairs[K comparable, V any](pairs ...Pair[K, V]) *AtomicOrderedMap[K, V] {
	result := NewWithCap[K, V](len(pairs))
	for _, pair := range pairs {
		result.setLocked(pair.Key, pair.Value)
	}

	return result
}

// FromSortedMap creates an ordered map in ascending key order.
// Nil input returns nil; a non-nil empty map returns an empty ordered map.
func FromSortedMap[K cmp.Ordered, V any](records map[K]V) *AtomicOrderedMap[K, V] {
	if records == nil {
		return nil
	}

	result := NewWithCap[K, V](len(records))
	for key, value := range records {
		result.pairs = append(result.pairs, Pair[K, V]{Key: key, Value: value})
	}

	slices.SortFunc(result.pairs, func(left, right Pair[K, V]) int {
		return cmp.Compare(left.Key, right.Key)
	})

	for idx, pair := range result.pairs {
		result.setIndexLocked(pair.Key, idx)
	}

	return result
}

func (m *AtomicOrderedMap[K, V]) Set(key K, value V) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.setLocked(key, value)
}

// Get returns the value for key, or the zero value and false if absent or m is nil.
func (m *AtomicOrderedMap[K, V]) Get(key K) (V, bool) {
	var zero V

	if m == nil {
		return zero, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	idx, ok := m.index[key]
	if !ok {
		return zero, false
	}

	return m.pairs[idx].Value, true
}

// Exists reports whether key is present. It returns false if m is nil.
func (m *AtomicOrderedMap[K, V]) Exists(key K) bool {
	if m == nil {
		return false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ok := m.index[key]

	return ok
}

func (m *AtomicOrderedMap[K, V]) Del(key K) {
	m.mu.Lock()
	defer m.mu.Unlock()

	idx, ok := m.index[key]
	if !ok {
		return
	}

	delete(m.index, key)

	m.pairs = slices.Delete(m.pairs, idx, idx+1)
	for offset, pair := range m.pairs[idx:] {
		m.setIndexLocked(pair.Key, idx+offset)
	}
}

func (m *AtomicOrderedMap[K, V]) Len() int {
	if m == nil {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.pairs)
}

func (m *AtomicOrderedMap[K, V]) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.clearLocked()
}

// Pairs returns all key-value pairs in insertion order.
// Nil-safe: returns nil if the AtomicOrderedMap is nil.
func (m *AtomicOrderedMap[K, V]) Pairs() []Pair[K, V] {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]Pair[K, V], len(m.pairs))
	copy(result, m.pairs)

	return result
}

// ForEach iterates all key-value pairs in insertion order without copying.
// If yield returns false, iteration stops and ForEach returns false.
// The read lock is held for the duration; yield must not call methods on m.
// Nil-safe: returns true if the AtomicOrderedMap is nil.
func (m *AtomicOrderedMap[K, V]) ForEach(yield func(K, V) bool) bool {
	if m == nil {
		return true
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, pair := range m.pairs {
		if !yield(pair.Key, pair.Value) {
			return false
		}
	}

	return true
}

// All supports ranging over pairs in insertion order. Like ForEach, it holds
// the read lock during iteration and yields no pairs on a nil receiver.
func (m *AtomicOrderedMap[K, V]) All(yield func(K, V) bool) {
	m.ForEach(yield)
}

// Records returns a map of all key-value pairs.
// Nil-safe: returns nil if the AtomicOrderedMap is nil.
func (m *AtomicOrderedMap[K, V]) Records() map[K]V {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[K]V, len(m.pairs))
	for _, pair := range m.pairs {
		result[pair.Key] = pair.Value
	}

	return result
}

// DeleteFunc removes entries matching the predicate.
// Nil-safe: no-op if the AtomicOrderedMap is nil.
func (m *AtomicOrderedMap[K, V]) DeleteFunc(pred func(K, V) bool) {
	if m == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	next := 0

	for idx, pair := range m.pairs {
		if pred(pair.Key, pair.Value) {
			delete(m.index, pair.Key)

			continue
		}

		if idx != next {
			m.pairs[next] = pair
			m.setIndexLocked(pair.Key, next)
		}

		next++
	}

	clear(m.pairs[next:])
	m.pairs = m.pairs[:next]
}

// Last returns the last pair in insertion order.
// Nil-safe: returns zero value and false if nil or empty.
func (m *AtomicOrderedMap[K, V]) Last() (Pair[K, V], bool) {
	var zero Pair[K, V]

	if m == nil {
		return zero, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(m.pairs) == 0 {
		return zero, false
	}

	return m.pairs[len(m.pairs)-1], true
}

// MarshalJSONTo encodes the pairs as an array in insertion order.
func (m *AtomicOrderedMap[K, V]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if m == nil {
		return errors.Wrap(enc.WriteToken(jsontext.Null), "marshal nil ordered map")
	}

	return errors.Wrap(json.MarshalEncode(enc, m.Pairs()), "marshal ordered map")
}

// UnmarshalJSONFrom replaces the map in the order of the input pair array.
func (m *AtomicOrderedMap[K, V]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if m == nil {
		return ErrAtomicOrderedMapNil
	}

	var pairs []Pair[K, V]

	err := json.UnmarshalDecode(dec, &pairs)
	if err != nil {
		return errors.Wrap(err, "unmarshal ordered map")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.clearLocked()

	for _, pair := range pairs {
		m.setLocked(pair.Key, pair.Value)
	}

	return nil
}

func (m *AtomicOrderedMap[K, V]) setLocked(key K, value V) {
	idx, ok := m.index[key]
	if ok {
		m.pairs[idx].Value = value

		return
	}

	if m.index == nil {
		m.index = make(map[K]int)
	}

	m.setIndexLocked(key, len(m.pairs))
	m.pairs = append(m.pairs, Pair[K, V]{Key: key, Value: value})
}

func (m *AtomicOrderedMap[K, V]) setIndexLocked(key K, idx int) {
	if key == key { //nolint:gocritic // Non-reflexive keys (such as NaN) can be iterated but never looked up.
		m.index[key] = idx
	}
}

func (m *AtomicOrderedMap[K, V]) clearLocked() {
	clear(m.index)
	clear(m.pairs)
	m.pairs = m.pairs[:0]
}

// Dict is a string-keyed ordered map that encodes as a JSON object.
// It preserves insertion order for programmatic writes and sorts names on
// JSON decode. A Dict must not be copied after first use.
type Dict[V any] AtomicOrderedMap[string, V]

// NewDict creates an empty Dict.
func NewDict[V any]() *Dict[V] {
	return NewDictWithCap[V](0)
}

// NewDictWithCap creates an empty Dict with preallocated capacity.
func NewDictWithCap[V any](n int) *Dict[V] {
	return (*Dict[V])(NewWithCap[string, V](n))
}

// DictFromPairs inserts pairs in the supplied order.
func DictFromPairs[V any](pairs ...Pair[string, V]) *Dict[V] {
	return (*Dict[V])(FromPairs(pairs...))
}

// DictFromMap creates a Dict in ascending name order, preserving nil input.
func DictFromMap[V any](records map[string]V) *Dict[V] {
	return (*Dict[V])(FromSortedMap(records))
}

// Get returns the stored value, or the zero value and false if absent or nil.
func (d *Dict[V]) Get(name string) (V, bool) {
	return d.ordered().Get(name)
}

// All visits pairs in order under a read lock. The callback must not call
// methods on d. A nil Dict yields no pairs.
func (d *Dict[V]) All(yield func(string, V) bool) {
	d.ordered().All(yield)
}

// Len returns the number of entries, or zero if d is nil.
func (d *Dict[V]) Len() int {
	return d.ordered().Len()
}

// Records returns a copy of the entries, or nil if d is nil.
func (d *Dict[V]) Records() map[string]V {
	return d.ordered().Records()
}

// Set inserts a new name at the end or updates it in place.
func (d *Dict[V]) Set(name string, value V) {
	d.ordered().Set(name, value)
}

// MarshalJSONTo writes the object directly to the caller's encoder so nested
// dictionaries inherit its options without buffering each subtree separately.
func (d *Dict[V]) MarshalJSONTo(enc *jsontext.Encoder) error {
	return errors.Wrap(json.MarshalEncode(enc, d.Records()), "marshal dict")
}

// UnmarshalJSONFrom replaces the entries in ascending name order.
// Reusing the caller's decoder lets nested values inherit RejectUnknownMembers.
func (d *Dict[V]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if d == nil {
		return errors.Wrap(ErrAtomicOrderedMapNil, "unmarshal dict")
	}

	var records map[string]V

	err := json.UnmarshalDecode(dec, &records)
	if err != nil {
		return err //nolint:wrapcheck // Avoid repeating a prefix for every nested Dict.
	}

	replacement := DictFromMap(records)
	ordered := d.ordered()

	ordered.mu.Lock()
	defer ordered.mu.Unlock()

	if replacement == nil {
		ordered.clearLocked()
	} else {
		ordered.pairs, ordered.index = replacement.pairs, replacement.index
	}

	return nil
}

func (d *Dict[V]) ordered() *AtomicOrderedMap[string, V] {
	return (*AtomicOrderedMap[string, V])(d)
}
