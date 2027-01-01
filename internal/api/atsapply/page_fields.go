package atsapply

import (
	"context"
	"log"
	"slices"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// withPageFields adds to a captured form what only the posting's own page asks (a
// Recruitee agreement box), so it is answered or asked before a run rather than stopping
// one. Best effort: a page that cannot be read leaves the form as captured.
func withPageFields(ctx context.Context, t applyform.Transport, claimed autoapply.Claimed, form applyform.Form) applyform.Form {
	if t == nil {
		return form
	}
	extra, err := applyform.PageFields(ctx, t, claimed.Provider, claimed.JobURL)
	if err != nil {
		log.Printf("atsapply: read the %s posting page for job %d: %v — using the captured form alone", claimed.Provider, claimed.JobID, err)
		return form
	}
	for _, f := range extra {
		if !slices.ContainsFunc(form.Fields, func(have applyform.Field) bool { return have.ID == f.ID }) {
			form.Fields = append(form.Fields, f)
		}
	}
	return form
}
