package buffer

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"sync"

	"github.com/mihakrumpestar/panix/pkg/no"
	"github.com/pkg/errors"
)

// LinesBufVer is a versioned, thread-safe wrapper around LinesBuf.
// It tracks a version counter incremented on every mutation for cache
// invalidation. Create with NewLinesBufVer.
//
// The inner LinesBuf is unexported to prevent accidental unsynchronized
// access. Use the locked methods (Write, Line, Len, etc.) for thread-safe
// access, or Snapshot() for a consistent copy.
type LinesBufVer struct {
	inner *LinesBuf

	version uint64
	mu      sync.Mutex

	_ no.Copy
}

// NewLinesBufVer creates a new LinesBufVer.
func NewLinesBufVer() *LinesBufVer {
	return &LinesBufVer{
		inner: NewLinesBuf(),
	}
}

// SetMaxLines sets the trim threshold. 0 means unlimited.
// Trimming happens in batches (10% of maxLines) to amortise cache rebuilds.
func (b *LinesBufVer) SetMaxLines(n uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.maxLines = n
}

// LineOffset returns the cumulative count of lines trimmed from the front.
func (b *LinesBufVer) LineOffset() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.inner.lineOffset
}

// Append appends bytes to the current (last) line. If no lines exist yet,
// a new line is started.
func (b *LinesBufVer) Append(buf []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.Append(buf)
}

// AppendString is a string version of Append.
func (b *LinesBufVer) AppendString(s string) {
	b.Append([]byte(s))
}

// Write writes a new line. The line data is copied into the contiguous buffer
// so the caller can safely reuse the source slice.
func (b *LinesBufVer) Write(line []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.WriteLine(line)
	b.version++
	b.maybeTrimLocked()
}

// WriteString writes a new line from a string.
func (b *LinesBufVer) WriteString(line string) {
	b.Write([]byte(line))
}

// WriteLines appends multiple lines.
func (b *LinesBufVer) WriteLines(lines [][]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.WriteLines(lines)
	b.version++
	b.maybeTrimLocked()
}

// OverrideLastLine rewrites the last line in-place.
func (b *LinesBufVer) OverrideLastLine(line []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.OverrideLastLine(line)
	b.version++
}

// RemoveLastLine removes the last line. No-op if empty.
func (b *LinesBufVer) RemoveLastLine() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.RemoveLastLine()
	b.version++
}

// Line returns the content of line i, or nil if out of bounds.
func (b *LinesBufVer) Line(index int) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	if index < 0 || index >= b.inner.Len() {
		return nil
	}

	return b.inner.Line(index)
}

// LastLine returns the content of the last line, or nil if empty.
func (b *LinesBufVer) LastLine() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.inner == nil {
		return nil
	}

	return b.inner.LastLine()
}

// Len returns the number of lines. Thread-safe.
func (b *LinesBufVer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.inner.Len()
}

// Version returns the current version counter.
func (b *LinesBufVer) Version() uint64 {
	if b == nil {
		return 0
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	return b.version
}

// Lines returns the lines as [][]byte.
// Allocates, prefer Line(i) when possible.
func (b *LinesBufVer) Lines() [][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.inner.Lines()
}

// Tail returns independent copies of up to maxLines trailing lines in their
// original order. Each copy contains at most the first maxLineBytes bytes.
func (b *LinesBufVer) Tail(maxLines, maxLineBytes int) [][]byte {
	if b == nil || maxLines <= 0 || maxLineBytes <= 0 {
		return nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	length := b.inner.Len()
	if length == 0 {
		return nil
	}

	count := min(length, maxLines)
	tail := make([][]byte, count)

	for i := range tail {
		line := b.inner.Line(length - count + i)
		tail[i] = make([]byte, min(len(line), maxLineBytes))
		copy(tail[i], line)
	}

	return tail
}

// String returns all lines joined by newlines.
func (b *LinesBufVer) String() string {
	return string(b.Bytes())
}

// Bytes returns all lines joined by newlines as a byte slice.
func (b *LinesBufVer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.inner.joinedLines()
}

// Reset clears all content. maxLines is preserved.
func (b *LinesBufVer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.Reset()
	b.version++
}

// CopyFrom replaces content with a copy of src under the lock.
// maxLines is preserved.
func (b *LinesBufVer) CopyFrom(src *LinesBuf) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.inner.Reset()
	b.inner.CopyFrom(src)
	b.version++
}

// Snapshot returns a copy of the inner LinesBuf under the lock.
// The caller must call Release() when done. Carries lineOffset but not maxLines.
func (b *LinesBufVer) Snapshot() *LinesBuf {
	b.mu.Lock()
	defer b.mu.Unlock()

	snap := NewLinesBuf()
	snap.CopyFrom(b.inner)

	return snap
}

// JSON

func (b *LinesBufVer) MarshalJSONTo(enc *jsontext.Encoder) error {
	b.mu.Lock()

	lines := make([]string, b.inner.Len())
	for i := range lines {
		lines[i] = string(b.inner.Line(i))
	}

	b.mu.Unlock()

	return errors.Wrap(json.MarshalEncode(enc, lines), "marshal lines")
}

func (b *LinesBufVer) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var lines []string

	err := json.UnmarshalDecode(dec, &lines)
	if err != nil {
		return errors.Wrap(err, "unmarshal lines")
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.inner == nil {
		b.inner = NewLinesBuf()
	} else {
		b.inner.Reset()
	}

	for _, line := range lines {
		b.inner.WriteString(line)
	}

	b.version++

	return nil
}

// maybeTrimLocked trims excess lines from the front when len > maxLines.
// Trims a batch (10% of maxLines, min 1) to avoid invalidating caches
// on every write. Does not bump version: the caller already did.
func (b *LinesBufVer) maybeTrimLocked() {
	if b.inner.maxLines == 0 {
		return
	}

	current := uint64(b.inner.Len()) //nolint:gosec // G115: line count is always non-negative
	if current <= b.inner.maxLines {
		return
	}

	excess := current - b.inner.maxLines

	// Trim at least 10% of maxLines to avoid trimming on every write.
	batchSize := max(b.inner.maxLines/10, 1) //nolint:mnd

	trimCount := max(batchSize, excess)

	b.inner.TrimFront(int(trimCount)) //nolint:gosec // G115: trimCount originated from int line count
}
