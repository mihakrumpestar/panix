package atomicpointer

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"sync/atomic"

	"github.com/pkg/errors"
)

type AtomicPointer[T any] struct {
	atomic.Pointer[T]
}

func New[T any]() *AtomicPointer[T] {
	ap := &AtomicPointer[T]{}

	var zero T
	ap.Pointer.Store(&zero)

	return ap
}

func (p *AtomicPointer[T]) Clear() {
	var zero T
	p.Pointer.Store(&zero)
}

// Update applies fun to a copy of the stored value and swaps the copy back,
// retrying while concurrent writers win the compare-and-swap. A nil stored
// pointer is legitimate (the JSON "null" round-trip state) and is handled as
// the zero value.
func (p *AtomicPointer[T]) Update(fun func(*T)) {
	for {
		old := p.Pointer.Load()

		var copied T
		if old != nil {
			copied = *old
		}

		fun(&copied)

		if p.Pointer.CompareAndSwap(old, &copied) {
			return
		}
	}
}

func (p *AtomicPointer[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if p == nil {
		return errors.Wrap(enc.WriteToken(jsontext.Null), "marshal nil atomic pointer")
	}

	return errors.Wrap(json.MarshalEncode(enc, p.Pointer.Load()), "marshal atomic pointer")
}

func (p *AtomicPointer[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var val *T

	err := json.UnmarshalDecode(dec, &val)
	if err != nil {
		return errors.Wrap(err, "unmarshal atomic pointer")
	}

	p.Pointer.Store(val)

	return nil
}
