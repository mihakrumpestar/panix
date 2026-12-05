package theme

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/pkg/errors"
)

// SpinnerInterval encodes as integer nanoseconds. It accepts duration strings
// or integer nanoseconds on input; null means unset.
type SpinnerInterval time.Duration

func (i SpinnerInterval) Duration() time.Duration {
	return time.Duration(i)
}

func (i *SpinnerInterval) UnmarshalJSON(data []byte) error {
	var raw any

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	err := decoder.Decode(&raw)
	if err != nil {
		return errors.Wrap(err, "decode duration")
	}

	switch value := raw.(type) {
	case string:
		parsed, parseErr := time.ParseDuration(value)
		if parseErr != nil {
			return errors.Wrapf(parseErr, "invalid duration %q", value)
		}

		*i = SpinnerInterval(parsed)
	case json.Number:
		parsed, parseErr := value.Int64()
		if parseErr != nil {
			return errors.Wrapf(parseErr, "invalid duration %q: expected an integer of nanoseconds", value)
		}

		*i = SpinnerInterval(parsed)
	case nil:
		*i = 0
	default:
		return errors.Errorf("invalid duration %v: expected a duration string like 120ms or an integer of nanoseconds", raw)
	}

	return nil
}
