package notify

import "testing"

func TestDigestDedupKey_IgnoresOrderAndKeepsTheSavedSearch(t *testing.T) {
	// The same jobs claimed in another order (UPDATE ... RETURNING promises no order).
	if a, b := digestDedupKey(1, []int64{3, 1, 2}), digestDedupKey(1, []int64{1, 2, 3}); a != b {
		t.Fatalf("same jobs in another order: %q vs %q", a, b)
	}
	// Two saved searches that match the same jobs are two events.
	if digestDedupKey(1, []int64{1, 2, 3}) == digestDedupKey(2, []int64{1, 2, 3}) {
		t.Fatal("two saved searches share one key")
	}
}
