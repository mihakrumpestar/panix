package style

import (
	"sync"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

// --- JoinScratch: pooled scratch arrays for join operations ---

type joinScratch struct {
	rows  []blockRow
	infos []blockInfo
}

var joinScratchPool = sync.Pool{
	New: func() any {
		return &joinScratch{
			rows:  make([]blockRow, 0, buffer.DefaultLinesBufLen),
			infos: make([]blockInfo, 0, 16), //nolint:mnd
		}
	},
}

func newJoinScratch() *joinScratch {
	return joinScratchPool.Get().(*joinScratch) //nolint:forcetypeassert
}

func (s *joinScratch) release() {
	clear(s.rows)
	s.rows = s.rows[:0]
	clear(s.infos)
	s.infos = s.infos[:0]
	joinScratchPool.Put(s)
}

func allocJoinScratch[T any](items *[]T, n int) []T {
	start := len(*items)
	end := start + n

	if end <= cap(*items) {
		*items = (*items)[:end]
	} else {
		newCap := cap(*items) * 2
		for newCap < end {
			newCap *= 2
		}

		grown := make([]T, end, newCap)
		copy(grown, *items)
		*items = grown
	}

	return (*items)[start:]
}
