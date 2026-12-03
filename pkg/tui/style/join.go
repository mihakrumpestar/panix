package style

import (
	"bytes"
	"math"

	"github.com/mihakrumpestar/panix/pkg/buffer"
)

// Position represents alignment along either axis.
// 0.0 = Top/Left, 0.5 = Center, 1.0 = Bottom/Right.
type Position float64

const (
	Top    Position = 0.0
	Left   Position = 0.0
	Center Position = 0.5
	Bottom Position = 1.0
	Right  Position = 1.0
)

const maxPadSpaces = 512

var padSpaces = bytes.Repeat([]byte(" "), maxPadSpaces)

type blockInfo struct {
	lines  [][]byte
	widths []int
	maxW   int
}

// JoinHorizontalBufs places LinesBuf blocks side by side and aligns them
// vertically (Top, Center, Bottom). The result replaces the contents of buf.
func JoinHorizontalBufs(buf *buffer.LinesBuf, pos Position, blocks ...*buffer.LinesBuf) {
	buf.Reset()

	if len(blocks) == 0 {
		return
	}

	if len(blocks) == 1 {
		buf.AppendFrom(blocks[0])

		return
	}

	joinScratch := newJoinScratch()
	defer joinScratch.release()

	infos := joinScratch.allocInfos(len(blocks))
	maxHeight := 0

	for i, block := range blocks {
		infos[i] = linesBufToBlockInfo(joinScratch, block)
		if len(infos[i].lines) > maxHeight {
			maxHeight = len(infos[i].lines)
		}
	}

	mergeBlocks(buf, infos, maxHeight, pos)
}

// linesBufToBlockInfo reads indexed lines and measures their cell widths.
func linesBufToBlockInfo(s *joinScratch, buf *buffer.LinesBuf) blockInfo {
	n := buf.Len()
	lines := s.allocLines(n)
	widths := s.allocWidths(n)
	maxW := 0

	for idx := range n {
		line := buf.Line(idx)
		lines[idx] = line

		w := CellWidth(line)

		widths[idx] = w
		if w > maxW {
			maxW = w
		}
	}

	return blockInfo{lines: lines, widths: widths, maxW: maxW}
}

func rowToLineIdx(row, numLines, maxHeight int, pos Position) int {
	if numLines >= maxHeight {
		return row
	}

	extra := maxHeight - numLines

	switch pos {
	case Top:
		if row < numLines {
			return row
		}

		return -1
	case Bottom:
		idx := row - extra
		if idx >= 0 {
			return idx
		}

		return -1
	default:
		split := int(math.Round(float64(extra) * float64(pos)))
		idx := row - split

		if idx >= 0 && idx < numLines {
			return idx
		}

		return -1
	}
}

func mergeBlocks(buf *buffer.LinesBuf, infos []blockInfo, maxHeight int, pos Position) {
	for row := range maxHeight {
		for blockIdx, info := range infos {
			lineIdx := rowToLineIdx(row, len(info.lines), maxHeight, pos)

			if lineIdx >= 0 {
				writeBlockLine(buf, blockIdx, info.lines[lineIdx], info.maxW-info.widths[lineIdx])
			} else {
				writeBlockLine(buf, blockIdx, nil, info.maxW)
			}
		}
	}
}

func writeBlockLine(buf *buffer.LinesBuf, blockIdx int, line []byte, pad int) {
	switch {
	case line == nil:
		p := padSpaces[:min(pad, maxPadSpaces)]
		if blockIdx == 0 {
			buf.WriteLine(p)
		} else {
			buf.AppendToLine(p)
		}
	case pad > 0:
		p := padSpaces[:min(pad, maxPadSpaces)]
		if blockIdx == 0 {
			buf.WriteLine(line, p)
		} else {
			buf.AppendToLine(line, p)
		}
	default:
		if blockIdx == 0 {
			buf.WriteLine(line)
		} else {
			buf.AppendToLine(line)
		}
	}
}
