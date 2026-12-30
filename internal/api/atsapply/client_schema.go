package atsapply

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// fetchSchema reuses internal/applyform's per-provider fetcher, live-fetching whenever one is
// registered. Deliberately NOT the storage-first order PreviewClient.schemaFor uses: a real
// submission must not read a possibly stale row captured for the job page's display.
//
// c.forms is reached only when a live fetch cannot answer: no fetcher registered, or a fetch
// that FAILED (a rate-limited host would otherwise fail every approved application before the
// browser). The stored row is also the one the candidate reviewed, and the fill still runs
// against the live page, which refuses a field the form no longer has. With nothing stored,
// the live fetch's own error is returned, so a transient failure stays retryable.
//
// The stored row does not cover a posting that is gone: applyform.ErrPostingGone comes back
// when the live fetch and the posting's own page both say so, or, with no fetcher to ask, the
// page alone.
func (c *Client) fetchSchema(ctx context.Context, claimed autoapply.Claimed) (applyform.Form, error) {
	fetcher, ok := c.fetchers[claimed.Provider]
	if !ok {
		form, storedOK, err := c.storedForm(ctx, claimed.JobID)
		if err != nil {
			return applyform.Form{}, err
		}
		if !storedOK {
			return applyform.Form{}, fmt.Errorf("%w: %q", errNoSchemaFetcher, claimed.Provider)
		}
		if err := c.checkPostingPage(ctx, claimed.JobURL); err != nil {
			return applyform.Form{}, err
		}
		return withPageFields(ctx, c.pages, claimed, form), nil
	}
	form, fetchErr := fetcher.Fetch(ctx, applyform.Claimed{
		JobID:      claimed.JobID,
		Provider:   claimed.Provider,
		ExternalID: claimed.ExternalID,
		URL:        claimed.JobURL,
	})
	if fetchErr == nil {
		return form, nil
	}
	stored, storedOK, err := c.storedForm(ctx, claimed.JobID)
	if err != nil || !storedOK {
		return applyform.Form{}, fetchErr
	}
	// "Gone" deletes the attempt, and a form API that moved would answer it for every posting at
	// once: the stored form is given up only when the posting's own page says the same.
	if errors.Is(fetchErr, applyform.ErrPostingGone) {
		if err := c.checkPostingPage(ctx, claimed.JobURL); err != nil {
			return applyform.Form{}, err
		}
	}
	log.Printf("atsapply: live %s form fetch for job %d failed (%v) — using the stored form", claimed.Provider, claimed.JobID, fetchErr)
	return stored, nil
}

// checkPostingPage returns applyform.ErrPostingGone when the posting's own page answers 404 or
// 410. Any other answer, or none, says nothing about the posting; a bot challenge is one of
// those, whatever status carries it.
func (c *Client) checkPostingPage(ctx context.Context, url string) error {
	if c.pages == nil {
		return nil
	}
	_, err := c.pages.GetHTML(ctx, url)
	var status *kit.StatusError
	if errors.As(err, &status) && !status.Challenge && kit.IsGone(err) {
		return fmt.Errorf("%w: %w", applyform.ErrPostingGone, err)
	}
	return nil
}

// storedForm reads the job's captured form, reporting false when no reader is wired.
func (c *Client) storedForm(ctx context.Context, jobID int64) (applyform.Form, bool, error) {
	if c.forms == nil {
		return applyform.Form{}, false, nil
	}
	return c.forms.GetStoredForm(ctx, jobID)
}
