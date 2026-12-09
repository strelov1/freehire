package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// The facade is documented as "encoding/json's API and output". These tests feed the same
// bytes and values to the facade and to encoding/json and fail on any difference in value,
// output bytes or error-ness (error text is compared too, since callers log and match it).
//
// Intentional divergences: none are known. If one is ever accepted, exclude it explicitly in
// skipInput below with the reason, so it is never skipped silently.

// skipInput reports whether an input is excluded from comparison. It is empty on purpose.
func skipInput([]byte) bool { return false }

var seeds = []string{
	``, `null`, `true`, `false`, `0`, `-0`, `1.5e300`, `1e400`, `123456789012345678901234567890`,
	`""`, `"aé😀\n"`, `"\ud800"`, `"\x"`, `"unterminated`,
	`[]`, `[1,2,3]`, `[1,]`, `[[[[[]]]]]`, `{}`, `{"a":1}`, `{"a":1,"a":2}`, `{"A":1,"a":2}`,
	`{"id":7,"name":"Go Engineer","tags":["go","remote"],"salary":{"min":100,"max":150.5},"ok":true,"note":null}`,
	`{"id":"7","name":5,"tags":"x","salary":[],"ok":"yes"}`,
	`{"ID":7,"NAME":"x","Tags":null,"extra":{"deep":[1,{"x":null}]}}`,
	` { "a" : [ 1 , 2 ] } `, `{"a":1}{"b":2}`, `{"a":1} trailing`, "\xef\xbb\xbf{}", "\xff", `{"a":"\xff"}`,
	`{"a":1e999}`, `{"id":-1,"u":300,"i8":200,"f":1e50}`, `[1,2,3,4,5,6,7,8,9]`,
	`{"when":"2024-01-31T12:30:45Z","raw":{"k":[1,2]},"num":12.50}`,
	`{"when":"not a time"}`, `{'a':1}`, `{"a":}`, `{a:1}`, `nul`, `tru`, `-`, `01`, `1.`, `.5`, `+1`,
}

type salary struct {
	Min float64 `json:"min"`
	Max float64 `json:"max,omitempty"`
}

// typed mixes the field shapes used across the codebase: tags, omitempty, pointers, embedded
// structs, maps, slices, RawMessage, json.Number-like strings and a case-insensitive key.
type typed struct {
	ID     int64             `json:"id"`
	Name   string            `json:"name"`
	Tags   []string          `json:"tags"`
	Salary *salary           `json:"salary,omitempty"`
	OK     bool              `json:"ok"`
	Note   *string           `json:"note"`
	U      uint8             `json:"u"`
	I8     int8              `json:"i8"`
	F      float32           `json:"f"`
	When   timeLike          `json:"when"`
	Raw    RawMessage        `json:"raw"`
	Num    Number            `json:"num"`
	Extra  map[string]any    `json:"extra"`
	Attrs  map[string]string `json:"attrs,omitempty"`
	Skip   string            `json:"-"`
	salary
}

// aliases keep the typed struct on the facade's re-exported types.
type (
	RawMessage = json.RawMessage
	Number     = json.Number
)

// timeLike has a custom UnmarshalJSON/MarshalJSON, to compare Marshaler/Unmarshaler paths.
type timeLike struct{ s string }

func (t *timeLike) UnmarshalJSON(b []byte) error {
	var s string
	if err := stdjson.Unmarshal(b, &s); err != nil {
		return err
	}
	if s != "" && !strings.Contains(s, "T") {
		return errors.New("timeLike: bad value")
	}
	t.s = s
	return nil
}

func (t timeLike) MarshalJSON() ([]byte, error) { return stdjson.Marshal(t.s) }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// errKind reports the concrete error type so a facade that returns a different type than
// encoding/json (breaking errors.As in callers) is caught.
func errKind(err error) string {
	var (
		syn *stdjson.SyntaxError
		typ *stdjson.UnmarshalTypeError
		inv *stdjson.InvalidUnmarshalError
	)
	switch {
	case err == nil:
		return ""
	case errors.As(err, &syn):
		return "syntax"
	case errors.As(err, &typ):
		return "type"
	case errors.As(err, &inv):
		return "invalid"
	default:
		return "other"
	}
}

func compareUnmarshal[T any](t *testing.T, name string, data []byte) {
	t.Helper()
	var want, got T
	werr := stdjson.Unmarshal(data, &want)
	gerr := json.Unmarshal(data, &got)
	if errText(werr) != errText(gerr) || errKind(werr) != errKind(gerr) {
		t.Fatalf("Unmarshal into %s of %q: error differs\n stdlib: %v (%s)\n facade: %v (%s)",
			name, data, werr, errKind(werr), gerr, errKind(gerr))
	}
	// Partially filled values after an error must match too: callers keep what decoded.
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("Unmarshal into %s of %q: value differs\n stdlib: %#v\n facade: %#v", name, data, want, got)
	}
	wb, wmerr := stdjson.Marshal(want)
	gb, gmerr := json.Marshal(got)
	if errText(wmerr) != errText(gmerr) || !bytes.Equal(wb, gb) {
		t.Fatalf("Marshal of %s from %q differs\n stdlib: %s (%v)\n facade: %s (%v)", name, data, wb, wmerr, gb, gmerr)
	}
}

func compareAll(t *testing.T, data []byte) {
	t.Helper()
	if skipInput(data) {
		return
	}
	compareUnmarshal[any](t, "any", data)
	compareUnmarshal[map[string]any](t, "map", data)
	compareUnmarshal[[]any](t, "slice", data)
	compareUnmarshal[typed](t, "typed", data)
	compareUnmarshal[*typed](t, "*typed", data)
	compareUnmarshal[string](t, "string", data)
	compareUnmarshal[int](t, "int", data)
	compareUnmarshal[float64](t, "float64", data)
	compareUnmarshal[[]string](t, "[]string", data)
	compareUnmarshal[map[string][]int](t, "map[string][]int", data)

	if stdjson.Valid(data) != json.Valid(data) {
		t.Fatalf("Valid(%q): stdlib %v, facade %v", data, stdjson.Valid(data), json.Valid(data))
	}

	// UseNumber and DisallowUnknownFields go through the Decoder.
	var wn, gn any
	wd := stdjson.NewDecoder(bytes.NewReader(data))
	gd := json.NewDecoder(bytes.NewReader(data))
	wd.UseNumber()
	gd.UseNumber()
	werr, gerr := wd.Decode(&wn), gd.Decode(&gn)
	if errText(werr) != errText(gerr) || !reflect.DeepEqual(wn, gn) {
		t.Fatalf("Decoder(UseNumber) of %q differs\n stdlib: %#v (%v)\n facade: %#v (%v)", data, wn, werr, gn, gerr)
	}
	var wt, gt typed
	wd = stdjson.NewDecoder(bytes.NewReader(data))
	gd = json.NewDecoder(bytes.NewReader(data))
	wd.DisallowUnknownFields()
	gd.DisallowUnknownFields()
	werr, gerr = wd.Decode(&wt), gd.Decode(&gt)
	if errText(werr) != errText(gerr) || !reflect.DeepEqual(wt, gt) {
		t.Fatalf("Decoder(DisallowUnknownFields) of %q differs\n stdlib: %#v (%v)\n facade: %#v (%v)", data, wt, werr, gt, gerr)
	}

	// Formatting helpers work on raw bytes, valid or not.
	for _, c := range []struct {
		name string
		want func(*bytes.Buffer, []byte) error
		got  func(*bytes.Buffer, []byte) error
	}{
		{"Compact",
			stdjson.Compact,
			json.Compact},
		{"Indent",
			func(d *bytes.Buffer, s []byte) error { return stdjson.Indent(d, s, ">", "  ") },
			func(d *bytes.Buffer, s []byte) error { return json.Indent(d, s, ">", "  ") }},
		{"HTMLEscape",
			func(d *bytes.Buffer, s []byte) error { stdjson.HTMLEscape(d, s); return nil },
			func(d *bytes.Buffer, s []byte) error { json.HTMLEscape(d, s); return nil }},
	} {
		var w, g bytes.Buffer
		werr, gerr := c.want(&w, data), c.got(&g, data)
		if errText(werr) != errText(gerr) || !bytes.Equal(w.Bytes(), g.Bytes()) {
			t.Fatalf("%s of %q differs\n stdlib: %q (%v)\n facade: %q (%v)", c.name, data, w.Bytes(), werr, g.Bytes(), gerr)
		}
	}
}

// compareMarshal feeds one decoded value to Marshal, MarshalIndent and an Encoder with HTML
// escaping toggled, and requires identical bytes.
func compareMarshal(t *testing.T, v any) {
	t.Helper()
	wb, werr := stdjson.Marshal(v)
	gb, gerr := json.Marshal(v)
	if errText(werr) != errText(gerr) || !bytes.Equal(wb, gb) {
		t.Fatalf("Marshal(%#v) differs\n stdlib: %s (%v)\n facade: %s (%v)", v, wb, werr, gb, gerr)
	}
	wb, werr = stdjson.MarshalIndent(v, "", "\t")
	gb, gerr = json.MarshalIndent(v, "", "\t")
	if errText(werr) != errText(gerr) || !bytes.Equal(wb, gb) {
		t.Fatalf("MarshalIndent(%#v) differs\n stdlib: %s (%v)\n facade: %s (%v)", v, wb, werr, gb, gerr)
	}
	for _, escape := range []bool{true, false} {
		var w, g bytes.Buffer
		we, ge := stdjson.NewEncoder(&w), json.NewEncoder(&g)
		we.SetEscapeHTML(escape)
		ge.SetEscapeHTML(escape)
		werr, gerr = we.Encode(v), ge.Encode(v)
		if errText(werr) != errText(gerr) || !bytes.Equal(w.Bytes(), g.Bytes()) {
			t.Fatalf("Encoder(escape=%v)(%#v) differs\n stdlib: %q (%v)\n facade: %q (%v)", escape, v, w.Bytes(), werr, g.Bytes(), gerr)
		}
	}
}

// TestDifferentialSeeds runs every seed under plain `go test`.
func TestDifferentialSeeds(t *testing.T) {
	for _, s := range seeds {
		compareAll(t, []byte(s))
	}
}

func FuzzJSONDifferential(f *testing.F) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		compareAll(t, data)
	})
}

// FuzzMarshalValues builds values from decoded input (so floats, big numbers, odd strings and
// nesting appear) plus raw strings and floats, and compares the encoded bytes.
func FuzzMarshalValues(f *testing.F) {
	for _, s := range seeds {
		f.Add([]byte(s), s, 0.0)
	}
	f.Add([]byte(`{}`), "<tag>&  \x00\xff", 1e21)
	f.Add([]byte(`[]`), "", math.Copysign(0, -1))
	f.Add([]byte(`[]`), "x", 1e-7)
	f.Fuzz(func(t *testing.T, data []byte, s string, fl float64) {
		var v any
		if stdjson.Unmarshal(data, &v) == nil {
			compareMarshal(t, v)
		}
		compareMarshal(t, s)
		compareMarshal(t, fl)
		compareMarshal(t, map[string]any{s: []any{fl, s, nil, v}})
		compareMarshal(t, []byte(s))
		compareMarshal(t, struct {
			A string  `json:"a,omitempty"`
			B float64 `json:"b,string"`
			C *int    `json:"c"`
		}{A: s, B: fl})
	})
}
