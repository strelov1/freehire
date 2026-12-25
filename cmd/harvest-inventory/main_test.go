package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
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

// A regional board is offered with its region, keyed apart from the default-region board of
// the same slug, so the harvest probes it on its region's hosts.
func TestRegionalURLIsACandidateWithItsRegion(t *testing.T) {
	for _, url := range []string{
		"https://jobs.eu.lever.co/coinspaid/0f9e8d7c-1111-2222-3333-444455556666",
		"https://www.jobs.eu.lever.co/coinspaid",
		"https://api.eu.lever.co/v0/postings/coinspaid?mode=json",
	} {
		var found bytes.Buffer
		input := `{"id":7,"source":"himalayas","description":"Apply: ` + url + `"}`
		if err := extract(strings.NewReader(input), &found, false); err != nil {
			t.Fatal(err)
		}
		var c candidate
		if err := json.Unmarshal(found.Bytes(), &c); err != nil {
			t.Fatalf("%s: %v (%s)", url, err, found.String())
		}
		defaultKey, _ := sources.BoardDedupeKey(sources.CompanyEntry{Provider: "lever", Board: "coinspaid"})
		if c.Provider != "lever" || c.Board != "coinspaid" || c.Region != "eu" || c.Key == defaultKey {
			t.Fatalf("%s: candidate = %+v, want lever/coinspaid in eu keyed apart from %q", url, c, defaultKey)
		}
	}
}
