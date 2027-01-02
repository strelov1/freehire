package flexjson

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestSanitizeStringsEscapesInsideStringOnly(t *testing.T) {
	raw := []byte("{\"a\":\"line one\nline two\",\n \"b\":1}")
	got := SanitizeStrings(raw)
	want := "{\"a\":\"line one\\nline two\",\n \"b\":1}"
	if string(got) != want {
		t.Errorf("SanitizeStrings = %q, want %q", got, want)
	}
}

func TestSanitizeStringsSkipsEscapedBackslash(t *testing.T) {
	// A literal backslash-quote inside the string must not flip inString off early.
	raw := []byte(`{"a":"quote: \" then a real newline` + "\n" + `end"}`)
	got := SanitizeStrings(raw)
	if strings.Contains(string(got), "\n") {
		t.Errorf("SanitizeStrings left a raw newline unescaped: %q", got)
	}
}

// A control byte with no two-character escape falls back to \u00XX, so the string's
// contents survive rather than the document being rejected.
func TestSanitizeStringsFallsBackToUnicodeEscape(t *testing.T) {
	raw := []byte("{\"a\":\"bell\x07\"}")

	var out struct {
		A string `json:"a"`
	}
	if err := json.Unmarshal(SanitizeStrings(raw), &out); err != nil {
		t.Fatalf("sanitised document still does not decode: %v", err)
	}
	if out.A != "bell\x07" {
		t.Errorf("decoded %q, want the bell byte preserved", out.A)
	}
}

// A backslash before a character JSON has no escape for is dropped, as JavaScript reads it, and
// every escape JSON does have is left as it is.
func TestSanitizeStringsDropsABackslashThatEscapesNothing(t *testing.T) {
	for raw, want := range map[string]string{
		`{"a":"SRE in AWS\<br />It\'s"}`:    `{"a":"SRE in AWS<br />It's"}`,
		"{\"a\":\"one\\\ntwo\"}":            `{"a":"one\ntwo"}`,
		`{"a":"\"\\\/\b\f\n\r\t\u00e9\\<"}`: `{"a":"\"\\\/\b\f\n\r\t\u00e9\\<"}`,
	} {
		got := SanitizeStrings([]byte(raw))
		if string(got) != want {
			t.Errorf("SanitizeStrings(%q) = %q, want %q", raw, got, want)
		}
		if !json.Valid(got) {
			t.Errorf("SanitizeStrings(%q) is still not JSON: %q", raw, got)
		}
	}
}
