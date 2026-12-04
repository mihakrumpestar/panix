package buffer

import (
	"strconv"
	"sync"
)

const (
	DefaultLinesBufLen = 5
)

// LinesBuf is a pooled buffer for building output lines in a single
// contiguous byte slice. Line boundaries are recorded as start offsets.
//
// Acquire with NewLineBuf, write lines with WriteLine, read with Line.
// Call Release when done; do not retain references after Release.
type LinesBuf struct {
	buf     []byte
	indexes []int

	// lineOffset is the cumulative count of lines trimmed from the front.
	// Carried through snapshots for viewport cache invalidation.
	lineOffset uint64

	// maxLines is the trim threshold (0 = unlimited).
	// Configuration: preserved by Reset, not copied by CopyFrom, zeroed by Release.
	maxLines uint64
}

var linesBufPool = sync.Pool{
	New: func() any {
		return &LinesBuf{
			buf:     make([]byte, 0, DefaultLinesBufLen*DefaultLineBufLen),
			indexes: make([]int, 0, DefaultLinesBufLen),
		}
	},
}

// NewLinesBuf returns a pooled LinesBuf. When size is provided, the
// internal buffer is pre-allocated to at least that byte capacity,
// avoiding incremental growth allocations. The caller is responsible
// for calculating the desired size (e.g. sum of all line lengths).
func NewLinesBuf(size ...int) *LinesBuf {
	buf := linesBufPool.Get().(*LinesBuf) //nolint:forcetypeassert

	if len(size) > 0 && size[0] > 0 {
		buf.Grow(0, size[0])
	}

	return buf
}

func (b *LinesBuf) Reset() {
	b.buf = b.buf[:0]
	b.indexes = b.indexes[:0]
	b.lineOffset = 0
	// maxLines is configuration, not content; preserved across Reset.
}

// Grow ensures capacity for at least lineCount lines totaling at least
// byteCount bytes, without changing length. Call before WriteLines to
// avoid incremental growth allocations.
func (b *LinesBuf) Grow(lineCount, byteCount int) {
	if byteCount > 0 && cap(b.buf) < byteCount {
		b.buf = append(make([]byte, 0, byteCount), b.buf...)
	}

	if lineCount > 0 && cap(b.indexes) < lineCount {
		b.indexes = append(make([]int, 0, lineCount), b.indexes...)
	}
}

func (b *LinesBuf) Release() {
	b.Reset()
	b.maxLines = 0
	linesBufPool.Put(b)
}

// WriteLine starts a new line and appends the given byte slices into it.
func (b *LinesBuf) WriteLine(parts ...[]byte) {
	b.indexes = append(b.indexes, len(b.buf))
	for _, p := range parts {
		b.buf = append(b.buf, p...)
	}
}

// WriteString starts a new line from a string.
func (b *LinesBuf) WriteString(line string) {
	b.WriteLine([]byte(line))
}

// WriteLines appends multiple lines.
func (b *LinesBuf) WriteLines(lines [][]byte) {
	for _, line := range lines {
		b.WriteLine(line)
	}
}

// AppendToLine appends byte slices to the current (last) line without
// starting a new one. Panics if no line has been started yet.
func (b *LinesBuf) AppendToLine(parts ...[]byte) {
	if len(b.indexes) == 0 {
		panic("AppendToLine called with no active line")
	}

	for _, p := range parts {
		b.buf = append(b.buf, p...)
	}
}

// EmptyLine appends an empty line.
func (b *LinesBuf) EmptyLine() {
	b.indexes = append(b.indexes, len(b.buf))
}

// Line returns the i-th line as a byte slice.
func (b *LinesBuf) Line(i int) []byte {
	start := b.indexes[i]

	end := len(b.buf)
	if i+1 < len(b.indexes) {
		end = b.indexes[i+1]
	}

	return b.buf[start:end]
}

// SetLine replaces the content of line idx, copying line into the buffer.
// The line count is unchanged and line is neither retained nor mutated.
// Panics if idx is out of range, matching Line.
func (b *LinesBuf) SetLine(idx int, line []byte) {
	start := b.indexes[idx]

	end := len(b.buf)
	if idx+1 < len(b.indexes) {
		end = b.indexes[idx+1]
	}

	delta := len(line) - (end - start)

	switch {
	case delta > 0:
		b.buf = append(b.buf, make([]byte, delta)...)
		copy(b.buf[end+delta:], b.buf[end:])
	case delta < 0:
		copy(b.buf[end+delta:], b.buf[end:])
		b.buf = b.buf[:len(b.buf)+delta]
	}

	copy(b.buf[start:], line)

	for j := idx + 1; j < len(b.indexes); j++ {
		b.indexes[j] += delta
	}
}

// Lines reconstructs [][]byte. Allocates, prefer Line(i).
func (b *LinesBuf) Lines() [][]byte {
	length := len(b.indexes)
	if length == 0 {
		return nil
	}

	out := make([][]byte, length)
	for i := range length {
		out[i] = b.Line(i)
	}

	return out
}

// OverrideLastLine replaces the content of the last line.
// If no lines exist, the content is written as the first line.
func (b *LinesBuf) OverrideLastLine(line []byte) {
	if len(b.indexes) == 0 {
		b.WriteLine(line)

		return
	}

	startIdx := b.indexes[len(b.indexes)-1]
	b.buf = b.buf[:startIdx]
	b.buf = append(b.buf, line...)
}

// RemoveLastLine removes the last line. No-op if the buffer is empty.
func (b *LinesBuf) RemoveLastLine() {
	if len(b.indexes) == 0 {
		return
	}

	startIdx := b.indexes[len(b.indexes)-1]
	b.buf = b.buf[:startIdx]
	b.indexes = b.indexes[:len(b.indexes)-1]
}

// TrimFront removes the first count lines and increments lineOffset.
// No-op if count <= 0. Clears the buffer if count >= Len().
func (b *LinesBuf) TrimFront(count int) {
	if count <= 0 || len(b.indexes) == 0 {
		return
	}

	b.lineOffset += uint64(count)

	if count >= len(b.indexes) {
		b.buf = b.buf[:0]
		b.indexes = b.indexes[:0]

		return
	}

	cutOffset := b.indexes[count]

	copy(b.buf, b.buf[cutOffset:])
	b.buf = b.buf[:len(b.buf)-cutOffset]

	remaining := len(b.indexes) - count
	for i := range remaining {
		b.indexes[i] = b.indexes[count+i] - cutOffset
	}

	b.indexes = b.indexes[:remaining]
}

// LineOffset returns the cumulative count of lines trimmed from the front.
func (b *LinesBuf) LineOffset() uint64 {
	return b.lineOffset
}

// MaxLines returns the trim threshold (0 = unlimited).
func (b *LinesBuf) MaxLines() uint64 {
	return b.maxLines
}

// LastLine returns the content of the last line, or nil if empty.
func (b *LinesBuf) LastLine() []byte {
	if len(b.indexes) == 0 {
		return nil
	}

	return b.Line(len(b.indexes) - 1)
}

// Len returns the number of lines written.
func (b *LinesBuf) Len() int {
	if b == nil {
		return 0
	}

	return len(b.indexes)
}

// Append appends bytes to the current (last) line. If no lines exist yet,
// a new line is started.
func (b *LinesBuf) Append(buf []byte) {
	if b.Len() == 0 {
		b.WriteLine(buf)
	} else {
		b.AppendToLine(buf)
	}
}

// AppendFrom bulk-copies all lines from src into b. Zero allocation when
// destination has enough capacity; single allocation on growth. No temp slices.
func (b *LinesBuf) AppendFrom(src *LinesBuf) {
	length := src.Len()
	if length == 0 {
		return
	}

	dst, base := b.appendLineData(src.buf, length)
	copyLineOffsets(dst, src.indexes, base)
}

// WriteLine1 starts a new line from 1 part. Non-variadic, inlinable.
func (b *LinesBuf) WriteLine1(p []byte) {
	b.indexes = append(b.indexes, len(b.buf))
	b.buf = append(b.buf, p...)
}

// WriteLine2 starts a new line from 2 parts. Faster than WriteLine(parts...).
func (b *LinesBuf) WriteLine2(p1, p2 []byte) {
	b.indexes = append(b.indexes, len(b.buf))
	b.buf = append(b.buf, p1...)
	b.buf = append(b.buf, p2...)
}

// WriteLine3 starts a new line from 3 parts. Faster than WriteLine(parts...).
func (b *LinesBuf) WriteLine3(p1, p2, p3 []byte) {
	b.indexes = append(b.indexes, len(b.buf))
	b.buf = append(b.buf, p1...)
	b.buf = append(b.buf, p2...)
	b.buf = append(b.buf, p3...)
}

// WritePaddedView bulk-copies a contiguous padded-line view into b.
// data contains all padded lines concatenated (no \n separators).
// offsets[i] is the byte offset of line i's start; offsets[end] is the
// exclusive end of the last line. Start and end are the visible line range.
// One bulk append for data, one slice extension for indexes, zero per-line
// overhead.
func (b *LinesBuf) WritePaddedView(data []byte, offsets []int, start, end int) {
	first := offsets[start]
	dst, base := b.appendLineData(data[first:offsets[end]], end-start)
	copyLineOffsets(dst, offsets[start:end], base-first)
}

// CopyFrom copies all data from src into b, reusing b's capacity when possible.
// Copies lineOffset but not maxLines (configuration).
func (b *LinesBuf) CopyFrom(src *LinesBuf) {
	b.buf = append(b.buf[:0], src.buf...)
	b.indexes = append(b.indexes[:0], src.indexes...)
	b.lineOffset = src.lineOffset
}

// AppendInt appends the decimal representation of val to buf and returns the
// extended buffer. Fast-path for 1–3 digit numbers; falls back to
// strconv.AppendInt for larger values. Zero allocations.
//
//nolint:mnd
func AppendInt(buf []byte, val int) []byte {
	if val < 0 {
		buf = append(buf, '-')
		val = -val
	}

	if val < 10 {
		//nolint:gosec // G115: safe - val<10, so '0'+val is in ['0','9']
		return append(buf, byte('0'+val))
	}

	if val < 100 {
		return append(buf, byte('0'+val/10), byte('0'+val%10))
	}

	if val < 1000 {
		buf = append(buf, byte('0'+val/100))
		buf = append(buf, byte('0'+(val/10)%10))

		return append(buf, byte('0'+val%10))
	}

	return strconv.AppendInt(buf, int64(val), 10)
}

// WriteLineInt starts a new line composed of prefix + decimal val + suffix,
// written directly into the buffer with zero allocations. Equivalent to
// fmt.Appendf(nil, "%s%d%s", prefix, val, suffix) but without interface{}
// boxing or fmt reflection overhead.
func (b *LinesBuf) WriteLineInt(prefix []byte, val int, suffix []byte) {
	b.indexes = append(b.indexes, len(b.buf))
	b.buf = append(b.buf, prefix...)
	b.buf = AppendInt(b.buf, val)
	b.buf = append(b.buf, suffix...)
}

func (b *LinesBuf) appendLineData(data []byte, count int) ([]int, int) {
	base := len(b.buf)
	b.buf = append(b.buf, data...)

	oldLen := len(b.indexes)
	newLen := oldLen + count

	if newLen <= cap(b.indexes) {
		b.indexes = b.indexes[:newLen]
	} else {
		newCap := cap(b.indexes) * 2
		for newCap < newLen {
			newCap *= 2
		}

		grown := make([]int, newLen, newCap)
		copy(grown, b.indexes[:oldLen])
		b.indexes = grown
	}

	return b.indexes[oldLen:], base
}

func copyLineOffsets(dst, src []int, base int) {
	for i, idx := range src {
		dst[i] = base + idx
	}
}

// joinedLines copies the lines with newline separators, not a trailing newline.
func (b *LinesBuf) joinedLines() []byte {
	count := b.Len()
	if count == 0 {
		return nil
	}

	out := make([]byte, 0, len(b.buf)+count-1)
	for i := range count {
		if i > 0 {
			out = append(out, '\n')
		}

		out = append(out, b.Line(i)...)
	}

	return out
}
