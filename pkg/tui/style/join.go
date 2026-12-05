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

const maxJoinPadCells = 512

// Unlike layout padding, join padding is never exposed in a returned row.
var joinPadding = bytes.Repeat([]byte(" "), maxJoinPadCells)

type blockRow struct {
	line  []byte
	width int
}

type blockInfo struct {
	rows      []blockRow
	maxW      int
	rowOffset int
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

	infos := allocJoinScratch(&joinScratch.infos, len(blocks))
	maxHeight := 0

	for blockIdx, block := range blocks {
		rows := allocJoinScratch(&joinScratch.rows, block.Len())
		info := blockInfo{rows: rows}

		for i := range rows {
			// Snapshot slice bounds before writes that may reuse storage.
			line := block.Line(i)
			width := CellWidth(line)
			rows[i] = blockRow{line: line, width: width}
			info.maxW = max(info.maxW, width)
		}

		infos[blockIdx] = info
		maxHeight = max(maxHeight, len(rows))
	}

	for i := range infos {
		if extra := maxHeight - len(infos[i].rows); extra > 0 {
			infos[i].rowOffset = int(math.Round(float64(extra) * float64(pos)))
		}
	}

	mergeBlocks(buf, infos, maxHeight)
}

func mergeBlocks(buf *buffer.LinesBuf, infos []blockInfo, maxHeight int) {
	for row := range maxHeight {
		for blockIdx, info := range infos {
			var line []byte

			pad := info.maxW

			lineIdx := row - info.rowOffset
			if lineIdx >= 0 && lineIdx < len(info.rows) {
				line = info.rows[lineIdx].line
				pad -= info.rows[lineIdx].width
			}

			padding := joinPadding[:min(pad, maxJoinPadCells)]
			if blockIdx == 0 {
				buf.WriteLine2(line, padding)
			} else {
				buf.AppendToLine(line, padding)
			}
		}
	}
}
