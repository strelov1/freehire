package aggregators

import (
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type joveoHTTP struct {
	body string
	err  error
	got  string
}

func (f *joveoHTTP) GetLargeText(_ context.Context, u string) (string, error) {
	f.got = u
	return f.body, f.err
}

const joveoTestURL = "https://feeds.joveo.com/workada.xml?token=sekrit"

func joveoFetch(t *testing.T, h *joveoHTTP) ([]kit.Job, error) {
	t.Helper()
	return NewJoveo(h, map[string]string{"workada": joveoTestURL}).Fetch(context.Background(), kit.CompanyEntry{Board: "workada"})
}

func TestJoveoFetchReadsFeedAndDropsJobsWithoutReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/joveo_feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	h := &joveoHTTP{body: string(raw)}
	jobs, err := joveoFetch(t, h)
	if err != nil {
		t.Fatal(err)
	}
	if h.got != joveoTestURL {
		t.Errorf("fetched %q, want %q", h.got, joveoTestURL)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (the one without referencenumber dropped)", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "W-1001" || j.Title != "Remote Freelance Writer" || j.Company != "Workada" {
		t.Errorf("job = %+v", j)
	}
	if j.URL != "https://click.joveo.com/track?id=W-1001&pub=tok" {
		t.Errorf("url not stored verbatim: %q", j.URL)
	}
	if j.Location != "Austin, TX, US" {
		t.Errorf("location = %q", j.Location)
	}
	if !strings.Contains(j.Description, "things") {
		t.Errorf("description = %q", j.Description)
	}
	if j.PostedAt == nil || j.PostedAt.Day() != 30 {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if jobs[1].PostedAt != nil || jobs[1].Location != "Toronto, CA" {
		t.Errorf("unparseable date / location: %+v", jobs[1])
	}
}

func TestJoveoFetchReadsGzippedFeed(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(`<source><job><referencenumber>1</referencenumber><url>https://x/1</url></job></source>`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	jobs, err := joveoFetch(t, &joveoHTTP{body: buf.String()})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs=%v err=%v", jobs, err)
	}
}

func TestJoveoFetchFailsWhenNoJobIsUsable(t *testing.T) {
	_, err := joveoFetch(t, &joveoHTTP{body: `<source><job><title>a</title></job><job><title>b</title></job></source>`})
	if err == nil {
		t.Fatal("want an error for a non-empty feed with no usable job")
	}
	jobs, err := joveoFetch(t, &joveoHTTP{body: `<source></source>`})
	if err != nil || len(jobs) != 0 {
		t.Errorf("an empty feed is quiet, not broken: jobs=%v err=%v", jobs, err)
	}
}

func TestJoveoFetchRedactsFeedURLAndRejectsUnknownBoard(t *testing.T) {
	_, err := joveoFetch(t, &joveoHTTP{err: errors.New("GET " + joveoTestURL + ": status 403")})
	if err == nil || strings.Contains(err.Error(), "sekrit") {
		t.Errorf("err = %v, want one without the token", err)
	}
	_, err = NewJoveo(&joveoHTTP{}, nil).Fetch(context.Background(), kit.CompanyEntry{Board: "nope"})
	if err == nil {
		t.Error("want an error for a board with no configured feed")
	}
}
