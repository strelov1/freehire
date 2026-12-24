package main

import (
	"context"
	"testing"
)

func TestHireologyProbe(t *testing.T) {
	const base = "https://api.hireology.com/v1/careers/"
	posting := func(status string) string { return `{"attributes":{"status":"` + status + `"}}` }
	getter := fakeGetter{
		base + "live":   `{"data":[` + posting("Open") + `,` + posting("Closed") + `,` + posting("Open") + `]}`,
		base + "lower":  `{"data":[` + posting("open") + `]}`,
		base + "closed": `{"data":[` + posting("Closed") + `,` + posting("Closed") + `]}`,
	}
	for slug, wantN := range map[string]int{"live": 2, "lower": 1, "closed": 0, "gone": 0} {
		name, n, err := (hireologyProber{}).probe(context.Background(), getter, slug)
		if name != "" || n != wantN || err != nil {
			t.Errorf(`probe(%s) = (%q, %d, %v), want ("", %d, nil)`, slug, name, n, err, wantN)
		}
	}
}
