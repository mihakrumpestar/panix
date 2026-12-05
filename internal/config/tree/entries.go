package tree

type Entry[T any] struct {
	Key   string `json:"key"`
	Value T      `json:"value"`
}

// Entries holds selected topology in wire order. Keys come from Nix attribute
// sets; the same array of key/value pairs is used in saved snapshots.
type Entries[T any] []Entry[T]

func (entries Entries[T]) Get(key string) (T, bool) {
	for _, entry := range entries {
		if entry.Key == key {
			return entry.Value, true
		}
	}

	var zero T

	return zero, false
}
