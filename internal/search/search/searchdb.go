package search

import "os"

// SearchDBEnabled reports whether the Meilisearch-compatible endpoint is the
// SearchDB bridge and supports its request extensions.
func SearchDBEnabled() bool {
	return os.Getenv("FREEHIRE_SEARCHDB") == "1"
}
