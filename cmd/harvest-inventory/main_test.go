package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestInventoryExtractsBoardAndPostingEvidence(t *testing.T) {
	input := `{"id":42,"source":"himalayas","company":"Ornn AI, Inc.","description":"Apply: https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789abc?utm_source=x&amp;v=1"}`
	var out bytes.Buffer
	if err := extract(strings.NewReader(input), &out, false); err != nil {
		t.Fatal(err)
	}
	var got candidate
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != "ashby" || got.Board != "ornn" || got.ExpectID != "12345678-1234-1234-1234-123456789abc" || got.JobID != 42 || got.Company != "Ornn AI, Inc." {
		t.Fatalf("candidate = %+v", got)
	}
	if !strings.Contains(got.URL, "&v=1") {
		t.Fatalf("URL not decoded: %s", got.URL)
	}
}

func TestInventoryNeverUsesPrivateOrFirstPartyJobs(t *testing.T) {
	input := `{"source":"himalayas","is_private":true,"url":"https://jobs.lever.co/acme"}
{"source":"greenhouse","url":"https://jobs.lever.co/acme"}`
	var out bytes.Buffer
	if err := extract(strings.NewReader(input), &out, false); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("private or first-party URLs escaped: %s", out.String())
	}
}

func TestBoardCatalogKeysFoldICIMSIdentity(t *testing.T) {
	input := `{"provider":"icims","board":"vet"}
{"provider":"icims","board":"careers-vet.icims.com"}`
	var out bytes.Buffer
	if err := extract(strings.NewReader(input), &out, true); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || lines[0] != lines[1] {
		t.Fatalf("keys differ: %s", out.String())
	}
}

func TestMalformedInputDoesNotLookLikeCompletedScan(t *testing.T) {
	if err := extract(strings.NewReader(`{"id":`), &bytes.Buffer{}, false); err == nil {
		t.Fatal("wanted input error")
	}
}

// A regional board found in a posting URL keys the same as its catalogue row, so a harvest
// never mistakes a known EU Lever board for a new one.
func TestRegionalURLKeysLikeTheCatalogue(t *testing.T) {
	var catalogue bytes.Buffer
	if err := extract(strings.NewReader(`{"provider":"lever","board":"coinspaid","region":"eu"}`), &catalogue, true); err != nil {
		t.Fatal(err)
	}
	var want string
	if err := json.Unmarshal(catalogue.Bytes(), &want); err != nil {
		t.Fatal(err)
	}
	var found bytes.Buffer
	input := `{"id":7,"source":"himalayas","description":"Apply: https://jobs.eu.lever.co/coinspaid/0f9e8d7c-1111-2222-3333-444455556666"}`
	if err := extract(strings.NewReader(input), &found, false); err != nil {
		t.Fatal(err)
	}
	var got candidate
	if err := json.Unmarshal(found.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", found.String(), err)
	}
	if got.Key != want {
		t.Fatalf("URL key %q, catalogue key %q", got.Key, want)
	}
}
