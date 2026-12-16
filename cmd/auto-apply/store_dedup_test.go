package main

import "testing"

// The first review keeps the key entries were always notified under; each review an agent's
// retry reopens gets its own, so the person hears about it.
func TestReadyForReviewDedupKey(t *testing.T) {
	if got := readyForReviewDedupKey(42, 0); got != "auto_apply_ready:42" {
		t.Errorf("first review key = %q", got)
	}
	if got := readyForReviewDedupKey(42, 2); got != "auto_apply_ready:42:2" {
		t.Errorf("reopened review key = %q", got)
	}
}
