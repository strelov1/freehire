package atsapply

import (
	"context"
	"fmt"
	"log"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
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
func (c *Client) fetchSchema(ctx context.Context, claimed autoapply.Claimed) (applyform.Form, error) {
	fetcher, ok := c.fetchers[claimed.Provider]
	if !ok {
		if form, storedOK, err := c.storedForm(ctx, claimed.JobID); err != nil || storedOK {
			return form, err
		}
		return applyform.Form{}, fmt.Errorf("%w: %q", errNoSchemaFetcher, claimed.Provider)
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
	log.Printf("atsapply: live %s form fetch for job %d failed (%v) — using the stored form", claimed.Provider, claimed.JobID, fetchErr)
	return stored, nil
}

// storedForm reads the job's captured form, reporting false when no reader is wired.
func (c *Client) storedForm(ctx context.Context, jobID int64) (applyform.Form, bool, error) {
	if c.forms == nil {
		return applyform.Form{}, false, nil
	}
	return c.forms.GetStoredForm(ctx, jobID)
}
