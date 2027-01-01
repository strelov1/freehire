package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/strelov1/freehire/internal/search/search"
)

func TestSearchBackendRoundTrip(t *testing.T) {
	engine := func(name string, id int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+name {
				t.Errorf("wrong key sent to %s", name)
			}
			w.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprintf(w, `{"hits":[{"id":%d}],"estimatedTotalHits":1}`, id); err != nil {
				t.Errorf("write %s response: %v", name, err)
			}
		}))
	}
	meili := engine("meili", 1)
	defer meili.Close()
	native := engine("searchdb", 2)
	defer native.Close()
	t.Setenv("FREEHIRE_SEARCHDB_URL", native.URL)
	t.Setenv("FREEHIRE_SEARCHDB_KEY", "searchdb")
	t.Setenv("FACETD_URL", "")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	for _, step := range []struct {
		flag string
		want int64
	}{{"", 1}, {"1", 2}, {"0", 1}} {
		t.Setenv("FREEHIRE_SEARCHDB", step.flag)
		if step.flag == "0" {
			t.Setenv("FREEHIRE_NATIVE_ADDR", "127.0.0.1:0")
		}
		client, err := apiSearchClient(t.Context(), nil, meili.URL, "meili")
		if err != nil {
			t.Fatal(err)
		}
		got, err := client.Search(t.Context(), search.SearchParams{Query: "go", Limit: 1})
		if err != nil || len(got.Hits) != 1 || got.Hits[0].ID != step.want {
			t.Fatalf("flag %q: expected job %d, got %+v, error %v", step.flag, step.want, got, err)
		}
	}
}

func TestSearchBackendConfig(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	if c, err := apiSearchClient(t.Context(), nil, "", ""); err != nil || c != nil {
		t.Fatal("search must stay optional")
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FACETD_URL", "http://localhost:8095")
	t.Setenv("SEARCH_FACET_ENGINE", "invalid")
	for _, tc := range []struct {
		url, key string
		valid    bool
	}{
		{"", "key", false},
		{"http://localhost:17802", "", false},
		{"bad", "key", false},
		{"http://localhost:17802", "key", true},
	} {
		t.Setenv("FREEHIRE_SEARCHDB_URL", tc.url)
		t.Setenv("FREEHIRE_SEARCHDB_KEY", tc.key)
		c, err := apiSearchClient(t.Context(), nil, "http://localhost:7700", "meili")
		if (err == nil) != tc.valid || (c != nil) != tc.valid {
			t.Fatalf("url %q, valid %t: %v", tc.url, tc.valid, err)
		}
	}
}
