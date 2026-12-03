package aggregators

import (
	"compress/gzip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"golang.org/x/net/html/charset"
)

// joveo adapts Joveo publisher feeds (programmatic job ads; freehire is a publisher paid per
// conversion on the employer's side). One feed is one board: board = the feed's name (e.g. the
// client "workada"), and the feed URLs come from JOVEO_FEEDS handed to NewJoveo
// (see registry_special.go), never from a board file, because a URL may carry a publisher token.
// The posting <url> is a tracked apply link and is stored verbatim: it is the only URL there is,
// so no probe can read a posting and the unseen sweep waits joveoSweepGrace.
type joveo struct {
	http  kit.LargeTextGetter
	feeds map[string]string
}

// joveoSweepGrace widens the unseen sweep for the reason whatjobsSweepGrace does: the url is a
// tracking link, so a withdrawn posting cannot be probed and only disappearing from the feed
// tells us.
const joveoSweepGrace = 14 * 24 * time.Hour

// NewJoveo builds the Joveo adapter over the given HTTP client and its name -> feed URL map.
func NewJoveo(c kit.LargeTextGetter, feeds map[string]string) kit.Source {
	return joveo{http: c, feeds: feeds}
}

func (joveo) Provider() string { return "joveo" }

// joveo carries many employers' postings, so it stays in the source facet.
func (joveo) Aggregator() {}

func (joveo) SweepGrace() time.Duration { return joveoSweepGrace }

// joveoFeed is the ONLY place that knows the feed's tag names.
// shortcut: the shape is the standard Indeed-style XML (<source><job>...), assumed until the
// real Joveo feed arrives; check the tag names against it, then drop this note.
type joveoFeed struct {
	Jobs []joveoJob `xml:"job"`
}

type joveoJob struct {
	Title       string `xml:"title"`
	Date        string `xml:"date"`
	Reference   string `xml:"referencenumber"`
	URL         string `xml:"url"`
	Company     string `xml:"company"`
	City        string `xml:"city"`
	State       string `xml:"state"`
	Country     string `xml:"country"`
	Description string `xml:"description"`
}

// Fetch reads one feed whole. A feed with postings none of which is usable (no referencenumber
// or url) is an error, so a changed tag name reads as an outage rather than an empty source.
func (j joveo) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	feedURL, ok := j.feeds[e.Board]
	if !ok {
		return nil, fmt.Errorf("joveo: no feed configured for board %q", e.Board)
	}
	body, err := j.http.GetLargeText(ctx, feedURL)
	if err != nil {
		// The URL may carry the publisher token and the client puts it in its errors.
		return nil, fmt.Errorf("joveo: board %q: %s", e.Board, strings.ReplaceAll(err.Error(), feedURL, "***"))
	}
	var r io.Reader = strings.NewReader(body)
	if strings.HasPrefix(body, "\x1f\x8b") { // gzipped feed served as a plain file
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, fmt.Errorf("joveo: board %q: %w", e.Board, err)
		}
		defer func() { _ = zr.Close() }()
		r = zr
	}
	var feed joveoFeed
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charset.NewReaderLabel
	if err := dec.Decode(&feed); err != nil {
		return nil, fmt.Errorf("joveo: board %q: %w", e.Board, err)
	}
	jobs := make([]kit.Job, 0, len(feed.Jobs))
	for _, p := range feed.Jobs {
		if id, u := strings.TrimSpace(p.Reference), strings.TrimSpace(p.URL); id != "" && u != "" {
			jobs = append(jobs, p.toJob(id, u))
		}
	}
	if len(feed.Jobs) > 0 && len(jobs) == 0 {
		return nil, fmt.Errorf("joveo: board %q: %d postings listed, none with a referencenumber and url", e.Board, len(feed.Jobs))
	}
	return jobs, nil
}

func (p joveoJob) toJob(id, u string) kit.Job {
	var loc []string
	for _, s := range []string{p.City, p.State, p.Country} {
		if s = strings.TrimSpace(s); s != "" {
			loc = append(loc, s)
		}
	}
	return kit.Job{
		ExternalID:  id,
		URL:         u,
		Title:       strings.TrimSpace(p.Title),
		Company:     strings.TrimSpace(p.Company),
		Location:    strings.Join(loc, ", "),
		Description: kit.SanitizeHTML(p.Description),
		PostedAt:    parseJoveoDate(p.Date),
	}
}

// parseJoveoDate tries the date shapes Indeed-style feeds use; an unreadable one is no date.
func parseJoveoDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t := kit.ParseLayout(layout, s); t != nil {
			return t
		}
	}
	return nil
}
