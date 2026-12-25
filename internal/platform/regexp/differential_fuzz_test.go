package regexp_test

import (
	"bufio"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	facade "github.com/strelov1/freehire/internal/platform/regexp"
)

// The facade is documented as "the standard library's API, syntax and results". These tests
// hold it to that: every (pattern, input) pair goes through the facade and through the
// standard library, and any difference in compile outcome or match results fails.
//
// Intentional divergences: none are known. If one is ever accepted, exclude it by name in
// skipPattern below with the reason, so it is never skipped silently.

// skipPattern reports whether a pattern is excluded from comparison. It is empty on purpose.
func skipPattern(string) bool { return false }

// templates exercise replacement expansion ($1, ${name}, $$, unknown groups) and literal use.
var templates = []string{"", "$1", "${1}x", "<$0>", "$$", "$name", "${name}", "$9", "a$1b$2c"}

// sharedInputs are fed to every seed pattern.
var sharedInputs = []string{
	"",
	"a",
	"Hello, World",
	"Senior Go Engineer (Remote) - $120k-$150k",
	"https://example.com/jobs/123?utm_source=x#top",
	"user@example.com, other.user+tag@sub.example.org",
	"line one\nline two\r\nline three\n",
	"  \t padded \u00a0 unicode \u2003 spaces ",
	"Привет, мир! 日本語 ñandú İstanbul ǅ ſ K",
	"2024-01-31T12:30:45Z 1,234.56 3.14e-10",
	"\xff\xfe invalid utf8 \xc3",
	strings.Repeat("ab", 50),
}

var edgePatterns = []string{
	``, `a`, `.`, `.*`, `(?s).*`, `(?m)^.*$`, `^`, `$`, `\b`, `\B`, `\A`, `\z`,
	`(a*)*`, `(a*)+`, `(a|ab)(c|bcd)(d*)`, `a*?`, `a+?b`, `(?U)a+`, `(?i)straße`,
	`(?P<year>\d{4})-(?P<month>\d{2})`, `(?:x)(y)?`, `[[:alpha:]]+`, `[^\x00-\x7f]+`,
	`\p{L}+`, `\p{Greek}`, `\PL`, `[\p{Lu}\d]+`, `x{2,5}`, `x{0}`, `(`, `[`, `a**`, `\8`, `(?<n>a)`,
	`\Qa.b\E+`, `(?i)k`, `\x{10FFFF}`, `[a-\d]`, `a{1001}`, `(?i)ǅ`, `\C`,
}

// codebasePatterns are the raw-string patterns passed to regexp.MustCompile across the
// repository, one per line (see testdata/codebase_patterns.txt).
func codebasePatterns(tb testing.TB) []string {
	tb.Helper()
	f, err := os.Open("testdata/codebase_patterns.txt")
	if err != nil {
		tb.Fatalf("open codebase patterns: %v", err)
	}
	defer func() { _ = f.Close() }()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		if sc.Text() != "" {
			out = append(out, sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		tb.Fatalf("read codebase patterns: %v", err)
	}
	return out
}

func allPatterns(tb testing.TB) []string {
	tb.Helper()
	return append(codebasePatterns(tb), edgePatterns...)
}

// compile builds the pattern with both engines. ok is false when both reject it; a pattern
// accepted by only one engine fails the test.
func compile(t *testing.T, pattern string, posix bool) (want *regexp.Regexp, got *facade.Regexp, ok bool) {
	t.Helper()
	var werr, gerr error
	if posix {
		want, werr = regexp.CompilePOSIX(pattern)
		got, gerr = facade.CompilePOSIX(pattern)
	} else {
		want, werr = regexp.Compile(pattern)
		got, gerr = facade.Compile(pattern)
	}
	if (werr == nil) != (gerr == nil) {
		t.Fatalf("compile %q (posix=%v): stdlib err=%v, facade err=%v", pattern, posix, werr, gerr)
	}
	return want, got, werr == nil
}

func same(t *testing.T, name, pattern, input string, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s differs for pattern %q input %q:\n stdlib: %#v\n facade: %#v", name, pattern, input, want, got)
	}
}

func compareOne(t *testing.T, pattern, input string, want *regexp.Regexp, got *facade.Regexp) {
	t.Helper()
	b := []byte(input)
	same(t, "String", pattern, input, want.String(), got.String())
	same(t, "NumSubexp", pattern, input, want.NumSubexp(), got.NumSubexp())
	same(t, "SubexpNames", pattern, input, want.SubexpNames(), got.SubexpNames())
	for _, n := range want.SubexpNames() {
		if n != "" {
			same(t, "SubexpIndex "+n, pattern, input, want.SubexpIndex(n), got.SubexpIndex(n))
		}
	}
	wp, wc := want.LiteralPrefix()
	gp, gc := got.LiteralPrefix()
	same(t, "LiteralPrefix", pattern, input, []any{wp, wc}, []any{gp, gc})

	same(t, "MatchString", pattern, input, want.MatchString(input), got.MatchString(input))
	same(t, "Match", pattern, input, want.Match(b), got.Match(b))
	same(t, "MatchReader", pattern, input, want.MatchReader(strings.NewReader(input)), got.MatchReader(strings.NewReader(input)))
	same(t, "FindStringIndex", pattern, input, want.FindStringIndex(input), got.FindStringIndex(input))
	same(t, "FindString", pattern, input, want.FindString(input), got.FindString(input))
	same(t, "FindStringSubmatch", pattern, input, want.FindStringSubmatch(input), got.FindStringSubmatch(input))
	same(t, "FindStringSubmatchIndex", pattern, input, want.FindStringSubmatchIndex(input), got.FindStringSubmatchIndex(input))
	same(t, "FindSubmatchIndex", pattern, input, want.FindSubmatchIndex(b), got.FindSubmatchIndex(b))
	same(t, "FindAllStringIndex", pattern, input, want.FindAllStringIndex(input, -1), got.FindAllStringIndex(input, -1))
	same(t, "FindAllStringIndex(2)", pattern, input, want.FindAllStringIndex(input, 2), got.FindAllStringIndex(input, 2))
	same(t, "FindAllString", pattern, input, want.FindAllString(input, -1), got.FindAllString(input, -1))
	same(t, "FindAllStringSubmatch", pattern, input, want.FindAllStringSubmatch(input, -1), got.FindAllStringSubmatch(input, -1))
	same(t, "FindAllStringSubmatchIndex", pattern, input, want.FindAllStringSubmatchIndex(input, -1), got.FindAllStringSubmatchIndex(input, -1))
	same(t, "FindAllSubmatchIndex", pattern, input, want.FindAllSubmatchIndex(b, -1), got.FindAllSubmatchIndex(b, -1))
	same(t, "Split", pattern, input, want.Split(input, -1), got.Split(input, -1))
	same(t, "Split(3)", pattern, input, want.Split(input, 3), got.Split(input, 3))

	for _, tpl := range templates {
		same(t, "ReplaceAllString "+tpl, pattern, input, want.ReplaceAllString(input, tpl), got.ReplaceAllString(input, tpl))
		same(t, "ReplaceAllLiteralString "+tpl, pattern, input, want.ReplaceAllLiteralString(input, tpl), got.ReplaceAllLiteralString(input, tpl))
		same(t, "ReplaceAll "+tpl, pattern, input, want.ReplaceAll(b, []byte(tpl)), got.ReplaceAll(b, []byte(tpl)))
		if m := want.FindStringSubmatchIndex(input); m != nil {
			same(t, "ExpandString "+tpl, pattern, input,
				string(want.ExpandString(nil, tpl, input, m)), string(got.ExpandString(nil, tpl, input, m)))
		}
	}
	same(t, "ReplaceAllStringFunc", pattern, input, want.ReplaceAllStringFunc(input, strings.ToUpper), got.ReplaceAllStringFunc(input, strings.ToUpper))

	// Longest switches leftmost-first to leftmost-longest on the same compiled value.
	want.Longest()
	got.Longest()
	same(t, "Longest FindStringSubmatchIndex", pattern, input, want.FindStringSubmatchIndex(input), got.FindStringSubmatchIndex(input))
	same(t, "Longest FindAllStringIndex", pattern, input, want.FindAllStringIndex(input, -1), got.FindAllStringIndex(input, -1))
}

// compare runs the pair through both syntaxes (Perl-like and POSIX) with fresh compiles, since
// Longest mutates the compiled value.
func compare(t *testing.T, pattern string, inputs ...string) {
	t.Helper()
	if skipPattern(pattern) {
		return
	}
	for _, posix := range []bool{false, true} {
		for _, input := range inputs {
			want, got, ok := compile(t, pattern, posix)
			if !ok {
				break
			}
			compareOne(t, pattern, input, want, got)
		}
	}
}

// TestDifferentialSeeds runs every seed pattern over the shared inputs under plain `go test`.
func TestDifferentialSeeds(t *testing.T) {
	for _, p := range allPatterns(t) {
		compare(t, p, sharedInputs...)
	}
}

func FuzzRegexpDifferential(f *testing.F) {
	for _, p := range allPatterns(f) {
		for _, in := range sharedInputs[:6] {
			f.Add(p, in)
		}
	}
	f.Fuzz(func(t *testing.T, pattern, input string) {
		compare(t, pattern, input)
	})
}

// FuzzQuoteMeta checks QuoteMeta output and that a quoted string matches itself.
func FuzzQuoteMeta(f *testing.F) {
	for _, s := range []string{"", "a.b", `\Q`, "[x]+(y)?", "$^{}|*?", "日本"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if w, g := regexp.QuoteMeta(s), facade.QuoteMeta(s); w != g {
			t.Fatalf("QuoteMeta(%q): stdlib %q, facade %q", s, w, g)
		}
		wm, werr := regexp.MatchString(regexp.QuoteMeta(s), s)
		gm, gerr := facade.MatchString(facade.QuoteMeta(s), s)
		if wm != gm || (werr == nil) != (gerr == nil) {
			t.Fatalf("MatchString(QuoteMeta(%q)): stdlib %v/%v, facade %v/%v", s, wm, werr, gm, gerr)
		}
	})
}
