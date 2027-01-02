package courses

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// unseenGrace is how long an open course may go unlisted by its source before it is taken
// as withdrawn.
const unseenGrace = 3 * 24 * time.Hour

// Store is what Run writes through; *db.Queries satisfies it.
type Store interface {
	CountOpenCourses(ctx context.Context, source string) (int64, error)
	UpsertCourse(ctx context.Context, arg db.UpsertCourseParams) (bool, error)
	CloseUnseenCourses(ctx context.Context, arg db.CloseUnseenCoursesParams) (int64, error)
}

// Report is what one run did, over all sources.
type Report struct {
	Failed   []string
	Seen     int
	Inserted int
	Rejected int // rows the database refused
	Closed   int64
}

// Run crawls every source and writes what it found. A source fails when it errors, answers
// nothing, answers under half of its open courses (a truncated catalogue looks like that)
// or holds a row the database refuses; such a row is skipped and counted, and the others are
// written. Nothing of a failed source is closed, and the run carries on with the next one.
func Run(ctx context.Context, store Store, sources []Source) (Report, error) {
	var rep Report
	for _, src := range sources {
		name, started := src.Provider(), time.Now()
		list, err := src.Fetch(ctx)
		if err != nil {
			log.Printf("courses: %s: fetch: %v", name, err)
			rep.Failed = append(rep.Failed, name)
			continue
		}
		list = storable(list)
		open, err := store.CountOpenCourses(ctx, name)
		if err != nil {
			return rep, fmt.Errorf("courses: %s: count open: %w", name, err)
		}
		written, inserted, rejected, err := upsertAll(ctx, store, name, list)
		rep.Inserted += inserted
		rep.Rejected += rejected
		rep.Seen += written
		if err != nil {
			log.Printf("courses: %s: %d of %d rows refused, first: %v", name, rejected, len(list), err)
			rep.Failed = append(rep.Failed, name)
			continue
		}
		if len(list) == 0 || int64(len(list))*2 < open {
			log.Printf("courses: %s: got %d courses with %d open: nothing closed", name, len(list), open)
			rep.Failed = append(rep.Failed, name)
			continue
		}
		closed, err := store.CloseUnseenCourses(ctx, db.CloseUnseenCoursesParams{
			Source:     name,
			SeenBefore: pgconv.Instant(started.Add(-unseenGrace)),
		})
		if err != nil {
			return rep, fmt.Errorf("courses: %s: close unseen: %w", name, err)
		}
		log.Printf("courses: %s: seen=%d new=%d closed=%d", name, len(list), inserted, closed)
		rep.Closed += closed
	}
	return rep, nil
}

// upsertAll writes every row it can: how many were written, how many of those were new, how
// many were refused, and why the first of those was. A cancelled run stops at once rather
// than refuse the rest one by one.
func upsertAll(ctx context.Context, store Store, source string, list []Course) (written, inserted, rejected int, first error) {
	for _, c := range list {
		isNew, err := store.UpsertCourse(ctx, params(source, c))
		if err != nil {
			rejected++
			if first == nil {
				first = fmt.Errorf("upsert %s: %w", c.ExternalID, err)
			}
			if ctx.Err() != nil {
				break
			}
			continue
		}
		written++
		if isNew {
			inserted++
		}
	}
	return written, inserted, rejected, first
}

// storable is what of one fetch goes into the table: each external id once, every text free
// of what Postgres refuses (NUL, broken UTF-8), names free of stray spaces, and https links
// only, since a link from a third party's catalogue is rendered as it comes.
func storable(list []Course) []Course {
	seen := make(map[string]bool, len(list))
	out := list[:0:0]
	for _, c := range list {
		c = sanitize(c)
		if seen[c.ExternalID] || c.Title == "" || !strings.HasPrefix(c.URL, "https://") {
			continue
		}
		if !strings.HasPrefix(c.ImageURL, "https://") {
			c.ImageURL = ""
		}
		seen[c.ExternalID] = true
		out = append(out, c)
	}
	return out
}

// sanitize returns c with every text field fit to store.
func sanitize(c Course) Course {
	for _, field := range []*string{&c.ExternalID, &c.URL, &c.ImageURL, &c.Summary, &c.Level, &c.Language} {
		*field = storableText(*field)
	}
	c.Title = strings.Join(strings.Fields(storableText(c.Title)), " ")
	c.Organization = strings.Join(strings.Fields(storableText(c.Organization)), " ")
	c.Skills = storableTexts(c.Skills)
	c.Certifications = storableTexts(c.Certifications)
	return c
}

func storableText(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
}

func storableTexts(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = storableText(s)
	}
	return out
}

func params(source string, c Course) db.UpsertCourseParams {
	return db.UpsertCourseParams{
		Source:         source,
		ExternalID:     c.ExternalID,
		Slug:           Slug(source, c.ExternalID, c.Title),
		Title:          c.Title,
		Provider:       c.Organization,
		URL:            c.URL,
		Summary:        c.Summary,
		Level:          c.Level,
		Language:       c.Language,
		DurationHours:  pgconv.Float8(c.DurationHours),
		IsFree:         pgconv.Bool(c.IsFree),
		ImageUrl:       c.ImageURL,
		Skills:         c.Skills,
		Certifications: c.Certifications,
	}
}
