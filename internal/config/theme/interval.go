package theme

import (
	"encoding/json/jsontext"
	"time"

	"github.com/pkg/errors"
)

// SpinnerInterval encodes as integer nanoseconds. It accepts duration strings
// or integer nanoseconds on input; null means unset.
type SpinnerInterval time.Duration

func (i SpinnerInterval) Duration() time.Duration {
	return time.Duration(i)
}

func (i *SpinnerInterval) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	token, err := dec.ReadToken()
	if err != nil {
		return errors.Wrap(err, "decode duration")
	}

	switch token.Kind() {
	case jsontext.KindString:
		value := token.String()

		parsed, parseErr := time.ParseDuration(value)
		if parseErr != nil {
			return errors.Wrapf(parseErr, "invalid duration %q", value)
		}

		*i = SpinnerInterval(parsed)
	case jsontext.KindNumber:
		parsed, parseErr := token.Int()
		if parseErr != nil {
			return errors.Wrapf(parseErr, "invalid duration %q: expected an integer of nanoseconds", token.String())
		}

		*i = SpinnerInterval(parsed)
	case jsontext.KindNull:
		*i = 0
	default:
		return errors.Errorf("invalid duration: expected a duration string like 120ms or an integer of nanoseconds, got %s", token.Kind())
	}

	return nil
}
