package stringbyte

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"unsafe"

	"github.com/pkg/errors"
)

// StringByte is a named string with zero-copy []byte access; comparability
// makes it usable as a map key.
type StringByte string

// Bytes returns the string's backing memory without allocating; the result is
// read-only, and modifying it corrupts the string.
//
//nolint:gosec // G103: intentional use of unsafe for zero-copy string→[]byte
func (sb StringByte) Bytes() []byte {
	if len(sb) == 0 {
		return nil
	}

	return unsafe.Slice(unsafe.StringData(string(sb)), len(sb))
}

// String returns the string representation.
func (sb StringByte) String() string {
	return string(sb)
}

// MarshalJSONTo also keeps types embedding StringByte, such as Xpath, strings.
func (sb StringByte) MarshalJSONTo(enc *jsontext.Encoder) error {
	return errors.Wrap(json.MarshalEncode(enc, string(sb)), "marshal StringByte")
}

func (sb *StringByte) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return errors.Wrap(json.UnmarshalDecode(dec, (*string)(sb)), "unmarshal StringByte")
}
