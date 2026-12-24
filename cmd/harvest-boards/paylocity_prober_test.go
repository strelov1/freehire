package main

import (
	"context"
	"testing"
)

func TestPaylocityProbe(t *testing.T) {
	const base = "https://recruiting.paylocity.com/Recruiting/Jobs/All/"
	getter := fakeGetter{
		base + "live":  `<script>window.pageData = {"Jobs":[{"JobId":1},{"JobId":2},{"JobId":3}]};</script>`,
		base + "quiet": `<script>window.pageData = {"Jobs":[]};</script>`,
	}
	for slug, wantN := range map[string]int{"live": 3, "quiet": 0, "gone": 0} {
		name, n, err := (paylocityProber{}).probe(context.Background(), getter, slug)
		if name != "" || n != wantN || err != nil {
			t.Errorf(`probe(%s) = (%q, %d, %v), want ("", %d, nil)`, slug, name, n, err, wantN)
		}
	}
}
