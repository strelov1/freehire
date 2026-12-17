// Package externalid defines the format of jobs.external_id, the board-namespaced posting key
// that with source is the catalogue's dedup key, the LIKE pattern selecting one board's keys,
// and the board key a long list of boards is matched by. It sits beside the storage because all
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

// BoardKey is what names a board in an external_id: the text before its first ':', which in SQL
// is split_part(external_id, ':', 1). A statement that leaves many boards out (a sharded run
// leaves out every other shard's) matches on it with `= ANY` over a constant array, which
// Postgres hashes, so the cost does not grow with the list. BoardPattern in a LIKE ANY is tried
// pattern by pattern on every row, which on thousands of boards costs seconds a statement.
//
// Every row of a board has the board's key, and no row of a board whose name holds no ':' has
// another's, so the key is exactly as narrow as BoardPattern for such a board. A name that does
// hold a ':' keys by what precedes it, which another board may share: leaving such a board out
// then leaves both out, the safe side for a statement that closes what it was not told to leave.
// A boardless entry has no key to give (its rows read ":<id>"); callers skip it.
func BoardKey(board string) string {
	key, _, _ := strings.Cut(board, ":")
	return key
}
