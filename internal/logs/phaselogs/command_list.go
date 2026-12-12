package phaselogs

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"sync"

	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/pkg/errors"
)

// commandList holds the ordered log of one phase attempt. Its JSON form is the
// commandLogs array written to snapshots, not the synchronization state.
type commandList struct {
	mu      sync.RWMutex
	entries []*command.CommandLog
}

func (l *commandList) Length() int {
	if l == nil {
		return 0
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	return len(l.entries)
}

func (l *commandList) Get(index int) (*command.CommandLog, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if index < 0 || index >= len(l.entries) {
		return nil, false
	}

	return l.entries[index], true
}

func (l *commandList) Last() (*command.CommandLog, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if len(l.entries) == 0 {
		return nil, false
	}

	return l.entries[len(l.entries)-1], true
}

// ForEach visits commands in order under a read lock without copying.
func (l *commandList) ForEach(yield func(int, *command.CommandLog) bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	for index, cmd := range l.entries {
		if !yield(index, cmd) {
			return
		}
	}
}

func (l *commandList) MarshalJSONTo(enc *jsontext.Encoder) error {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.entries == nil {
		return errors.Wrap(enc.WriteToken(jsontext.Null), "marshal nil command list")
	}

	return errors.Wrap(json.MarshalEncode(enc, l.entries), "marshal atomic slice")
}

func (l *commandList) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var entries []*command.CommandLog

	err := json.UnmarshalDecode(dec, &entries)
	if err != nil {
		return errors.Wrap(err, "unmarshal atomic slice")
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = entries

	return nil
}

func (l *commandList) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = l.entries[:0]
}
