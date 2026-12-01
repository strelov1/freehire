// Package regexp is the one place the repository picks its regular-expression engine. Every
// other package imports this one instead of "regexp" or a third-party engine, so switching
// engines is an edit to this file alone (depguard enforces it).
//
// The engine is github.com/MoeForge/moego/regexp: the standard library's API, syntax and
// results with linear-time matching several times faster (#5139). To go back to the standard
// library, replace the import below with "regexp"; every name here exists there too.
package regexp

import engine "github.com/MoeForge/moego/regexp"

// Regexp is a compiled regular expression.
type Regexp = engine.Regexp

var (
	Compile          = engine.Compile
	CompilePOSIX     = engine.CompilePOSIX
	MustCompile      = engine.MustCompile
	MustCompilePOSIX = engine.MustCompilePOSIX
	Match            = engine.Match
	MatchReader      = engine.MatchReader
	MatchString      = engine.MatchString
	QuoteMeta        = engine.QuoteMeta
)
