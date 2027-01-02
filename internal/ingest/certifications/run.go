package certifications

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// unseenGrace is how long an open certification may go unlisted by its source before it is
// taken as withdrawn, so one bad run closes nothing.
const unseenGrace = 3 * 24 * time.Hour

// Store is what Run writes through; *db.Queries satisfies it.
type Store interface {
	AdoptCertification(ctx context.Context, arg db.AdoptCertificationParams) error
	UpsertCertification(ctx context.Context, arg db.UpsertCertificationParams) (db.UpsertCertificationRow, error)
	CountOpenCertificationsBySource(ctx context.Context, source string) (int64, error)
	CloseUnseenCertifications(ctx context.Context, arg db.CloseUnseenCertificationsParams) (int64, error)
	ListCertificationsToCount(ctx context.Context) ([]db.ListCertificationsToCountRow, error)
	SetCertificationJobCount(ctx context.Context, arg db.SetCertificationJobCountParams) error
}

// Counter is how many open postings the site's search returns for a phrase.
type Counter interface {
	Count(ctx context.Context, phrase string) (int64, error)
}

// Report is what one run did, per source and overall.
type Report struct {
	Failed      []string
	Seen        int
	Inserted    int
	Closed      int64
	Counted     int
	CountFailed int
}

// Run reads every source, writes what it found and then counts the postings for each open
// certification. A source closes nothing when its fetch fails, is ErrPartial, comes back
// empty, or holds less than half of what is open from it (a truncated answer); it is then
// reported as failed and the run carries on with the rest. A count that cannot be read
// leaves the previous one in place.
func Run(ctx context.Context, store Store, counter Counter, sources []Source) (Report, error) {
	var rep Report
	for _, src := range sources {
		name := src.Provider()
		started := time.Now()
		certs, err := src.Fetch(ctx)
		partial := errors.Is(err, ErrPartial)
		if partial {
			log.Printf("certifications: %s: nothing closed: %v", name, err)
			rep.Failed = append(rep.Failed, name)
		} else if err != nil {
			log.Printf("certifications: %s: fetch: %v", name, err)
			rep.Failed = append(rep.Failed, name)
			continue
		}
		open, err := store.CountOpenCertificationsBySource(ctx, name)
		if err != nil {
			return rep, fmt.Errorf("certifications: %s: count open: %w", name, err)
		}
		certs = unique(certs)
		inserted, err := upsertAll(ctx, store, name, certs)
		if err != nil {
			return rep, err
		}
		rep.Seen += len(certs)
		rep.Inserted += inserted
		if partial {
			continue
		}
		if len(certs) == 0 || int64(len(certs))*2 < open {
			log.Printf("certifications: %s: returned %d of %d open, nothing closed", name, len(certs), open)
			rep.Failed = append(rep.Failed, name)
			continue
		}
		closed, err := store.CloseUnseenCertifications(ctx, db.CloseUnseenCertificationsParams{
			Source:     name,
			SeenBefore: pgconv.Instant(started.Add(-unseenGrace)),
		})
		if err != nil {
			return rep, fmt.Errorf("certifications: %s: close unseen: %w", name, err)
		}
		log.Printf("certifications: %s: seen=%d new=%d closed_unseen=%d", name, len(certs), inserted, closed)
		rep.Closed += closed
	}
	err := countJobs(ctx, store, counter, &rep)
	return rep, err
}

// unique drops a repeat of an external id or a slug within one fetch.
func unique(certs []Certification) []Certification {
	ids := make(map[string]bool, len(certs))
	slugs := make(map[string]bool, len(certs))
	out := certs[:0:0]
	for _, c := range certs {
		if !ids[c.ExternalID] && !slugs[c.Slug] {
			ids[c.ExternalID], slugs[c.Slug] = true, true
			out = append(out, c)
		}
	}
	return out
}

func upsertAll(ctx context.Context, store Store, source string, certs []Certification) (int, error) {
	inserted := 0
	for _, c := range certs {
		skills := c.Skills
		if skills == nil {
			skills = []string{}
		}
		if err := store.AdoptCertification(ctx, db.AdoptCertificationParams{
			Slug: c.Slug, Source: source, ExternalID: c.ExternalID,
		}); err != nil {
			return inserted, fmt.Errorf("certifications: %s: adopt %s: %w", source, c.Slug, err)
		}
		row, err := store.UpsertCertification(ctx, db.UpsertCertificationParams{
			Slug:         c.Slug,
			Source:       source,
			ExternalID:   c.ExternalID,
			Name:         c.Name,
			Issuer:       c.Issuer,
			Category:     c.Category,
			Level:        c.Level,
			URL:          c.URL,
			Summary:      c.Summary,
			Skills:       skills,
			SearchPhrase: SearchPhrase(c.Slug),
		})
		if err != nil {
			return inserted, fmt.Errorf("certifications: %s: upsert %s: %w", source, c.ExternalID, err)
		}
		if row.Inserted {
			inserted++
		}
	}
	return inserted, nil
}

func countJobs(ctx context.Context, store Store, counter Counter, rep *Report) error {
	rows, err := store.ListCertificationsToCount(ctx)
	if err != nil {
		return fmt.Errorf("certifications: list to count: %w", err)
	}
	for _, r := range rows {
		n, err := counter.Count(ctx, r.SearchPhrase)
		if err != nil {
			log.Printf("certifications: count %s: %v", r.Slug, err)
			rep.CountFailed++
			continue
		}
		if err := store.SetCertificationJobCount(ctx, db.SetCertificationJobCountParams{
			ID: r.ID, JobCount: pgconv.Int8(&n),
		}); err != nil {
			return fmt.Errorf("certifications: set count of %s: %w", r.Slug, err)
		}
		rep.Counted++
	}
	return nil
}
