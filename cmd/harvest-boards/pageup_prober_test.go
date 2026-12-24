package main

import (
	"context"
	"testing"
)

func TestPageupProbe(t *testing.T) {
	url := func(board string) string {
		return "https://careers.pageuppeople.com/" + board + "/cw/en/search/?page-items=1"
	}
	spy := &headerSpy{fakeGetter: fakeGetter{
		url("111"): `{"count":7}`,
		url("222"): `{"count":0}`,
	}}
	for board, wantN := range map[string]int{"111": 7, "222": 0, "333": 0} {
		name, n, err := (pageupProber{}).probe(context.Background(), spy, board)
		if name != "" || n != wantN || err != nil {
			t.Errorf(`probe(%s) = (%q, %d, %v), want ("", %d, nil)`, board, name, n, err, wantN)
		}
	}
	// Without this header PageUp answers with the HTML page instead of the JSON envelope.
	for _, headers := range spy.sent {
		if got := headers["X-Requested-With"]; got != "XMLHttpRequest" {
			t.Errorf("request carried X-Requested-With = %q, want XMLHttpRequest", got)
		}
	}
	if len(spy.sent) != 3 {
		t.Errorf("made %d header requests, want 3", len(spy.sent))
	}
}
