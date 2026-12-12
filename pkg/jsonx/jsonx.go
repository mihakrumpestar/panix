package jsonx

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"

	"github.com/pkg/errors"
)

// Decode requires exact field names and rejects unknown project or theme options.
func Decode(b []byte, v any) error {
	return errors.Wrap(json.Unmarshal(b, v, json.RejectUnknownMembers(true)), "JSON decoder")
}

// Encode writes one indented, newline-terminated report or snapshot. Keep
// named collections sorted and distinguish nil from explicit empty collections.
func Encode(value any, writer io.Writer) error {
	encoder := jsontext.NewEncoder(writer,
		jsontext.WithIndent("  "),
		// Captured command output, probe results and errors may contain
		// arbitrary bytes. Replace invalid UTF-8 on output only.
		jsontext.AllowInvalidUTF8(true),
		jsontext.EscapeForHTML(true),
		jsontext.EscapeForJS(true),
		json.Deterministic(true),
		json.FormatNilMapAsNull(true),
		json.FormatNilSliceAsNull(true),
	)

	return errors.Wrap(json.MarshalEncode(encoder, value), "JSON encoder")
}
