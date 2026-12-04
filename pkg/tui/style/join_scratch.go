package style

import (
	"sync"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

// --- JoinScratch: pooled scratch arrays for join operations ---

type joinScratch struct {
	lines  [][]byte
	widths []int
	infos  []blockInfo
}

var joinScratchPool = sync.Pool{
	New: func() any {
		return &joinScratch{
			lines:  make([][]byte, 0, buffer.DefaultLinesBufLen),
			widths: make([]int, 0, buffer.DefaultLinesBufLen),
			infos:  make([]blockInfo, 0, 16), //nolint:mnd
		}
	},
}

func newJoinScratch() *joinScratch {
	return joinScratchPool.Get().(*joinScratch) //nolint:forcetypeassert
}

func (s *joinScratch) reset() {
	s.lines = s.lines[:0]
	s.widths = s.widths[:0]
	s.infos = s.infos[:0]
}

func (s *joinScratch) release() {
	s.reset()
	joinScratchPool.Put(s)
}

func (s *joinScratch) allocLines(n int) [][]byte {
	lines := allocJoinScratch(&s.lines, n)
	clear(lines)

	return lines
}

func (s *joinScratch) allocWidths(n int) []int {
	return allocJoinScratch(&s.widths, n)
}

func (s *joinScratch) allocInfos(n int) []blockInfo {
	return allocJoinScratch(&s.infos, n)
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
