// Package json is the one place the repository picks its JSON codec. Every other package
// imports this one instead of "encoding/json" or a third-party codec, so switching codecs is
// an edit to this file alone (depguard enforces it).
//
// The codec is github.com/MoeForge/moego/json: encoding/json's API and output, several times
// faster (#4858). Its value, interface and error types ARE encoding/json's (type aliases), so
// errors.As, type switches and Marshaler implementations behave the same under either codec.
// To go back to the standard library, replace the import below with "encoding/json"; every
// name here exists there too.
package json

import engine "github.com/MoeForge/moego/json"

type (
	Decoder               = engine.Decoder
	Delim                 = engine.Delim
	Encoder               = engine.Encoder
	InvalidUnmarshalError = engine.InvalidUnmarshalError
	Marshaler             = engine.Marshaler
	MarshalerError        = engine.MarshalerError
	Number                = engine.Number
	RawMessage            = engine.RawMessage
	SyntaxError           = engine.SyntaxError
	Token                 = engine.Token
	UnmarshalTypeError    = engine.UnmarshalTypeError
	Unmarshaler           = engine.Unmarshaler
	UnsupportedTypeError  = engine.UnsupportedTypeError
	UnsupportedValueError = engine.UnsupportedValueError
)

var (
	Compact       = engine.Compact
	HTMLEscape    = engine.HTMLEscape
	Indent        = engine.Indent
	Marshal       = engine.Marshal
	MarshalIndent = engine.MarshalIndent
	NewDecoder    = engine.NewDecoder
	NewEncoder    = engine.NewEncoder
	Unmarshal     = engine.Unmarshal
	Valid         = engine.Valid
)
