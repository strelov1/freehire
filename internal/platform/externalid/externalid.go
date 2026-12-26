// Package externalid defines the format of jobs.external_id, the board-namespaced posting key
// that with source is the catalogue's dedup key, the LIKE pattern selecting one board's keys,
// and the prefixes a long list of boards is matched by. It sits beside the storage because all
// three are properties of the column; the escaping exists for the (source, external_id
// text_pattern_ops) index. internal/platform/db's integration test asserts they agree.
package externalid

import (
	"fmt"
	"strings"
)

// Namespace is the single definition of the external_id format: the platform's posting id
// namespaced by board, so two companies on one platform cannot collide. A boardless source
// passes an empty board (":<id>"). Both write paths to UpsertJob, the ingest pipeline (via
// jobIdentity) and the link-source adapters (via tg-extract's CompleteLinks), MUST route through
// here so a Telegram-linked job dedups against the same posting crawled from a board.
func Namespace(board, externalID string) string {
	return fmt.Sprintf("%s:%s", board, externalID)
}

// likeSpecial escapes the three characters LIKE reads as syntax, backslash first so the escapes
// it introduces are not escaped again.
var likeSpecial = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// LikePrefix is the LIKE pattern matching every string that starts with prefix, escaped the same
// way as BoardPattern; used as the board-scoped close's url predicate for a region-scoped board.
func LikePrefix(prefix string) string {
	return likeSpecial.Replace(prefix) + "%"
}

// BoardPattern is the LIKE pattern matching every external_id Namespace would produce for a
// board, and nothing else. It rides the (source, external_id text_pattern_ops) index.
//
// The board name is escaped because an underscore (Capital_One) would match any character and
// claim a sibling board's postings.
func BoardPattern(board string) string {
	return likeSpecial.Replace(board) + ":%"
}

// SplitBoards says how the statements that leave boards out match their rows. A board's rows are
// the external_ids that start with "board:" (BoardPattern says it as a LIKE pattern). But a LIKE ANY
// is tried pattern by pattern on every row, which costs seconds on the ~15,000 boards a sharded run
// leaves out (join, paylocity), so the statements look the row's own prefixes up in a constant
// array instead, which Postgres hashes: the cost does not grow with the list.
//
// The prefixes of a row are the text up to its first ':' and the text up to its second ':'. A name
// with no ':' ("acme") is the first ("acme:"), a name with one ("cid:site", adp's) the second
// ("cid:site:"), so a sibling board that shares the first half of the name is not left out with
// it. Both are exactly the rows BoardPattern matches, whatever follows the name in the id.
//
// A name with two or more ':' has no prefix the statements compute: it goes to patterns and is
// matched by LIKE as before. No board has one today, and only such a board pays for the LIKE.
//
// A boardless entry (an empty name) has no namespace to leave out; callers do not pass one.
func SplitBoards(boards []string) (prefixes, patterns []string) {
	for _, board := range boards {
		if strings.Count(board, ":") > 1 {
			patterns = append(patterns, BoardPattern(board))
			continue
		}
		prefixes = append(prefixes, Namespace(board, ""))
	}
	return prefixes, patterns
}

// NumericID reads the platform's posting id from an external_id ("it-jobs:5922558051"): the
// part after the last colon, which must be all ASCII digits. Anything else answers false, because
// a URL built from it would read some other page.
func NumericID(externalID string) (string, bool) {
	id := externalID[strings.LastIndex(externalID, ":")+1:]
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return "", false
	}
	return id, true
}
