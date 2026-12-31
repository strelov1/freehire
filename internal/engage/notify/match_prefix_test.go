package notify

import (
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

func TestMatch_SavedPrefix(t *testing.T) {
	for _, tc := range []struct {
		suffix string
		want   bool
	}{{"&q_prefix=true", true}, {"&q_prefix=false", false}, {"", false}} {
		store := &fakeStore{active: []db.ListActiveSubscriptionsRow{{ID: 1, Query: "q=eng" + tc.suffix, StartAt: ts(time.Now())}}}
		s := &fakeSearcher{}
		if _, err := New(store, s, &fakeNotifier{}, DefaultConfig()).Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(s.calls) != 1 || s.calls[0].Query != "eng" || s.calls[0].Prefix != tc.want || !s.calls[0].AllWords {
			t.Errorf("saved option %q: calls = %+v", tc.suffix, s.calls)
		}
	}
}
