package flexjson

import "strings"

// jsonControlCharEscapes maps a raw control byte to the two-byte escape json.Unmarshal
// accepts in its place; a byte absent here (rare outside \n/\r/\t) falls back to \u00XX.
var jsonControlCharEscapes = map[byte]string{'\n': `\n`, '\r': `\r`, '\t': `\t`}

// jsonEscapes are the characters JSON lets a backslash stand before.
const jsonEscapes = `"\/bfnrtu`

const hexDigits = "0123456789abcdef"

// SanitizeStrings repairs the string literals of scraped JSON, where a site interpolated raw text
// without escaping it: a raw control byte (0x00-0x1F) is escaped, and a backslash before a
// character JSON has no escape for is dropped, as JavaScript reads it ("\<" is "<", "\'" is "'").
// Everything outside a string (whitespace between tokens) is left untouched, and so is a valid
// document.
//
// It is the byte-level counterpart of the scalar types: encoding/json abandons the whole document
// on the first thing it dislikes.
func SanitizeStrings(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	inString, escaped := false, false
	for i, b := range raw {
		switch {
		case !inString:
			if b == '"' {
				inString = true
			}
			out = append(out, b)
		case escaped:
			escaped = false
			out = append(out, b)
		case b == '\\':
			if i+1 < len(raw) && strings.IndexByte(jsonEscapes, raw[i+1]) < 0 {
				continue
			}
			escaped = true
			out = append(out, b)
		case b == '"':
			inString = false
			out = append(out, b)
		case b < 0x20:
			if esc, ok := jsonControlCharEscapes[b]; ok {
				out = append(out, esc...)
			} else {
				out = append(out, '\\', 'u', '0', '0', hexDigits[b>>4], hexDigits[b&0xf])
			}
		default:
			out = append(out, b)
		}
	}
	return out
}
