// Package courses crawls online courses and learning paths from public course catalogues
// into the courses table. It is a sibling of the job crawl, like events: each source is one
// adapter returning []Course; Run upserts them and closes what a source stopped listing.
package courses

import (
	"context"
	"fmt"
	"time"
)

// Level is how much a course asks of its student; the values match courses_level_check.
// "" means the source does not say.
const (
	LevelBeginner     = "beginner"
	LevelIntermediate = "intermediate"
	LevelAdvanced     = "advanced"
)

// Course is one listing as a source describes it, already mapped to freehire's vocabulary.
// Whatever a source does not say is left empty or nil, never guessed.
type Course struct {
	ExternalID string
	Title      string
	// Organization teaches the course (the table's provider column).
	Organization  string
	URL           string
	Summary       string
	Level         string
	Language      string // lowercase ISO 639-1
	DurationHours *float64
	IsFree        *bool
	ImageURL      string
	Skills        []string // internal/dict/skilltag
	// Certifications the course names by programme or exam code, or that its source links it
	// to; slugs of internal/dict/certification.
	Certifications []string
}

// Source is one course catalogue. Provider is its stable id (the source column).
type Source interface {
	Provider() string
	Fetch(ctx context.Context) ([]Course, error)
}

// JSONGetter fetches a URL and decodes its JSON body; *sources.Client satisfies it.
type JSONGetter interface {
	GetJSON(ctx context.Context, url string, v any) error
}

// pagePause is the wait between two pages of one catalogue.
const pagePause = 1500 * time.Millisecond

// All builds every adapter over one client. The order is the crawl order, and the list
// shows the newest rows first, so the catalogue closest to tech jobs goes last.
func All(c JSONGetter) []Source {
	return []Source{
		newCoursera(c, pagePause),
		newMIT(c, pagePause),
		newMicrosoft(c),
	}
}

// Providers are the ids of every source, in crawl order.
func Providers() []string {
	all := All(nil)
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = s.Provider()
	}
	return out
}

// whole refuses a paged read that came back short of the total its catalogue reports: rows
// lost between shifting pages would otherwise be closed as gone. A couple of percent may
// come and go while the pages are read.
func whole(got, total int) error {
	if got < total-total/50 {
		return fmt.Errorf("read %d of %d courses", got, total)
	}
	return nil
}

// pause waits between pages, giving up when the run is cancelled.
func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
