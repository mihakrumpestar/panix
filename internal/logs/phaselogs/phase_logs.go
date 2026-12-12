package phaselogs

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/pkg/errors"
)

type PhaseLogs struct {
	*atomicorderedmap.AtomicOrderedMap[phase.Phase, *PhaseLog]
}

func NewPhaseLogs() *PhaseLogs {
	return &PhaseLogs{atomicorderedmap.New[phase.Phase, *PhaseLog]()}
}

func (pl *PhaseLogs) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if pl.AtomicOrderedMap == nil {
		pl.AtomicOrderedMap = atomicorderedmap.New[phase.Phase, *PhaseLog]()
	}

	return errors.Wrap(json.UnmarshalDecode(dec, pl.AtomicOrderedMap), "unmarshal phase logs")
}

// GetOrCreate retrieves or creates a PhaseLog for the given phase.
func (pl *PhaseLogs) GetOrCreate(phase phase.Phase) *PhaseLog {
	phaseLog, ok := pl.AtomicOrderedMap.Get(phase)
	if ok {
		return phaseLog
	}

	phaseLog = NewPhaseLog()
	pl.AtomicOrderedMap.Set(phase, phaseLog)

	return phaseLog
}
