package jsonerror

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/pkg/errors"
)

// JSONError wraps an error with JSON marshal/unmarshal support.
// Go's error interface cannot be unmarshaled from JSON, so we serialize as a string.
// Nil *JSONError means no error, non-nil means error is set.
type JSONError struct {
	err error
}

func New(err error) *JSONError {
	if err == nil {
		return nil
	}

	return &JSONError{err: err}
}

func (e *JSONError) Err() error {
	if e == nil {
		return nil
	}

	return e.err
}

func (e *JSONError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}

	return e.err.Error()
}

func (e *JSONError) MarshalJSONTo(enc *jsontext.Encoder) error {
	if e == nil || e.err == nil {
		return errors.Wrap(enc.WriteToken(jsontext.Null), "marshal nil error")
	}

	return errors.Wrap(json.MarshalEncode(enc, e.err.Error()), "marshal error message")
}

func (e *JSONError) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var message *string

	err := json.UnmarshalDecode(dec, &message)
	if err != nil {
		return errors.Wrap(err, "unmarshal error message")
	}

	e.err = nil
	if message != nil {
		e.err = errors.New(*message)
	}

	return nil
}
