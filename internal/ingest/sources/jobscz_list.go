package sources

import (
	"context"
	"fmt"
	"slices"
)

// jobsczSlackPercent and jobsczSlackCards are how far short of its stated total a finished listing
// may end: a total can run a card or two above what the pages carry, and postings move between the
// pages while they are read. On 2026-12-27 the worst slice ended 0.3% short, and the fields together
// 0.9% short of the site's total.
const (
	jobsczSlackPercent = 5
	jobsczSlackCards   = 3
)

// jobsczCut reports that a listing read to its end carried too few of the postings it states.
func jobsczCut(read, stated int) bool {
	return stated-read > max(jobsczSlackCards, stated*jobsczSlackPercent/100)
}

// list reads the whole catalogue or fails: one slice per field, the IT fields first, and a field
// the search cannot hold in one query (more than jobsczReach rows) split again by region. A posting
// filed under several fields, or placed in several regions, is read more than once and kept
// once.
func (s jobscz) list(ctx context.Context) ([]jobsczItem, error) {
	var out []jobsczItem
	byID := map[string]bool{}
	add := func(items []jobsczItem) {
		for _, it := range items {
			if !byID[it.ID] {
				byID[it.ID] = true
				out = append(out, it)
			}
		}
	}
	fields := append([]string{}, jobsczITFields...)
	for _, f := range jobsczFields {
		if !slices.Contains(jobsczITFields, f) {
			fields = append(fields, f)
		}
	}
	for _, f := range fields {
		if err := s.walkField(ctx, f, add); err != nil {
			return nil, err
		}
	}
	// The unfiltered search states the size of the catalogue from its second page on; the first is
	// the search form. Far fewer read means a field jobsczFields does not name; none at all, a
	// broken search.
	_, total, err := s.open(ctx, "", "", 2)
	if err != nil {
		return nil, err
	}
	if total == 0 || jobsczCut(len(out), total) {
		return nil, fmt.Errorf("jobscz: the fields named %d of the %d postings the site states", len(out), total)
	}
	return out, nil
}

// open reads page n of a query and how many postings the query holds. A page that states no number
// is an error: taken for an empty slice, it would close the postings it stands for.
func (s jobscz) open(ctx context.Context, region, field string, n int) (page string, total int, err error) {
	page, err = s.get(ctx, jobsczQuery(region, field, n))
	if err != nil {
		return "", 0, fmt.Errorf("jobscz: region %q field %q page %d: %w", region, field, n, err)
	}
	total, ok := jobsczTotal(page)
	if !ok {
		return "", 0, fmt.Errorf("jobscz: region %q field %q page %d states no number of postings", region, field, n)
	}
	return page, total, nil
}

// walkField reads one field, or its regions when the field is too large for one query.
func (s jobscz) walkField(ctx context.Context, field string, add func([]jobsczItem)) error {
	first, stated, err := s.open(ctx, "", field, 1)
	if err != nil {
		return err
	}
	if stated <= jobsczReach {
		return s.walkPages(ctx, "", field, first, stated, add)
	}
	read := map[string]bool{}
	for _, region := range jobsczRegions {
		first, total, err := s.open(ctx, region, field, 1)
		if err != nil {
			return err
		}
		if total > jobsczReach {
			return fmt.Errorf("jobscz: region %q field %q holds %d postings, more than the search reaches (%d)", region, field, total, jobsczReach)
		}
		err = s.walkPages(ctx, region, field, first, total, func(items []jobsczItem) {
			for _, it := range items {
				read[it.ID] = true
			}
			add(items)
		})
		if err != nil {
			return err
		}
	}
	if jobsczCut(len(read), stated) {
		return fmt.Errorf("jobscz: the regions of field %q named %d of the %d postings it states", field, len(read), stated)
	}
	return nil
}

// walkPages reads a slice's pages from the first, which is already in hand, to the last one its total
// names. Only that one may stand empty: the site counts postings it does not show (on 2026-12-27 a
// field of 962 had 960 cards and nothing on its 33rd page).
func (s jobscz) walkPages(ctx context.Context, region, field, first string, total int, add func([]jobsczItem)) error {
	read := map[string]bool{}
	page := first
	last := (total + jobsczPageSize - 1) / jobsczPageSize
	for n := 1; n <= last; n++ {
		if n > 1 {
			var err error
			page, _, err = s.open(ctx, region, field, n)
			if err != nil {
				return err
			}
		}
		cards := jobsczCards(page)
		if len(cards) == 0 && n < last {
			return fmt.Errorf("jobscz: region %q field %q page %d of %d has no card", region, field, n, last)
		}
		for _, c := range cards {
			read[c.ID] = true
		}
		add(cards)
	}
	if jobsczCut(len(read), total) {
		return fmt.Errorf("jobscz: region %q field %q named %d of the %d postings it states", region, field, len(read), total)
	}
	return nil
}
