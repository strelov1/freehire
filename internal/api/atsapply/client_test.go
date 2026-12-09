package atsapply

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	aiplan "github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// Lever always parks on its captcha before any fetcher or browser is touched — a nil
// fetchers map would panic if this short-circuit were ever removed, which is deliberate:
// it proves nothing downstream runs for this provider.
// Lever parks for the reason that is TRUE of it — no fill path exists for the provider —
// rather than for a captcha that a live measurement found on only some of its postings
// (see TestPreviewClient_ALeverAttemptReachesItsSchema for what was measured).
func TestSubmit_LeverParksAsNotImplementedRatherThanOnACaptcha(t *testing.T) {
	c := &Client{fetchers: nil}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "lever"}, nil)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || result.Reason != reasonSubmissionNotImplemented {
		t.Errorf("result = %+v, want parked/%s", result, reasonSubmissionNotImplemented)
	}
}

// Recruitee (and any other source jobs.source can carry that internal/ingest/applyform
// never registered a Fetcher for) has no schema fetcher at all — before this fix,
// fetchSchema's plain error bubbled up as an ordinary retryable Fail, so an attempt for one
// of these silently burned the whole retry budget toward a dead-letter instead of parking
// honestly like Ashby/Workable's own "submission not yet implemented" outcome.
func TestSubmit_ParksHonestlyWhenNoSchemaFetcherIsRegistered(t *testing.T) {
	c := &Client{fetchers: nil}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "recruitee"}, nil)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || result.Reason != reasonSubmissionNotImplemented {
		t.Errorf("result = %+v, want parked/%s", result, reasonSubmissionNotImplemented)
	}
}

// A provider with no live fetcher (Recruitee) reaches field resolution using a stored form
// instead of parking immediately — an incomplete resolution proves the stored form was
// actually read and used: Unmapped names the real missing field, not the generic
// reasonSubmissionNotImplemented a provider with no schema at all would report.
func TestSubmit_UsesAStoredFormWhenNoLiveFetcherIsRegistered(t *testing.T) {
	reader := &fakeFormReader{found: true, form: applyform.Form{Fields: []applyform.Field{
		{ID: "first_name", Label: "First name", Type: applyform.TypeText, Required: true},
	}}}
	c := &Client{fetchers: nil, forms: reader}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "recruitee"}, map[string]string{})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || len(result.Unmapped) != 1 || result.Unmapped[0].ID != "first_name" {
		t.Fatalf("result = %+v, want parked with first_name named as unmapped — proves the stored form's own field reached resolution", result)
	}
}

// The stored-form fallback still parks honestly when nothing is stored either — same
// outcome as no fetcher at all, just reached through a live c.forms that found nothing
// rather than a nil one.
func TestSubmit_ParksHonestlyWhenAFormReaderFindsNothingStored(t *testing.T) {
	reader := &fakeFormReader{found: false}
	c := &Client{fetchers: nil, forms: reader}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "recruitee"}, nil)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || result.Reason != reasonSubmissionNotImplemented {
		t.Errorf("result = %+v, want parked/%s", result, reasonSubmissionNotImplemented)
	}
}

// A provider that already has a live fetcher must keep using it — apply_forms holds a row
// for Ashby too (cmd/capture-apply-form captures it for the job page's own display), so a
// stored-form-first order would silently prefer that possibly-stale row over a fresh fetch
// for a real submission. Found by design review before this shipped: the first draft of
// this change mirrored PreviewClient.schemaFor's storage-first order, which is right for a
// cheap preview but wrong here.
func TestSubmit_AProviderWithALiveFetcherIgnoresAStoredForm(t *testing.T) {
	fetcher := &fakeFetcher{form: applyform.Form{Fields: []applyform.Field{
		{ID: "from_live_fetch", Label: "From live fetch", Type: applyform.TypeText, Required: true},
	}}}
	reader := &fakeFormReader{found: true, form: applyform.Form{Fields: []applyform.Field{
		{ID: "from_stored_form", Label: "From stored form", Type: applyform.TypeText, Required: true},
	}}}
	c := &Client{fetchers: map[string]applyform.Fetcher{"ashby": fetcher}, forms: reader}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "ashby"}, map[string]string{})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if !fetcher.called {
		t.Error("live fetcher was not called, want it preferred over the stored form for a provider that has one")
	}
	if len(result.Unmapped) != 1 || result.Unmapped[0].ID != "from_live_fetch" {
		t.Fatalf("unmapped = %+v, want the live-fetched field named, not the stored form's", result.Unmapped)
	}
}

// A fully-resolved stored form now executes: Recruitee is in browserUseProviders, so the
// plan built from apply_forms is handed to the cloud agent against the posting page (its
// form lives there). Before, it parked with reasonSubmissionNotImplemented — the outcome
// every production Recruitee attempt reached.
func TestSubmit_AFullyResolvedStoredFormExecutesThroughTheCloudAgent(t *testing.T) {
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	reader := &fakeFormReader{found: true, form: applyform.Form{Fields: []applyform.Field{
		{ID: "first_name", Label: "First name", Type: applyform.TypeText, Required: true},
		// A Recruitee choice: its option values are numeric ids its page never shows, the
		// label is what the candidate reads. Keyed by id so no drafter is needed.
		{ID: "notice_period", Label: "Notice period", Type: applyform.TypeSelect, Required: true, Options: []applyform.Option{
			{Label: "Immediately", Value: "6956748"}, {Label: "1 month", Value: "6956749"},
		}},
	}}}
	url, runBody, _, _ := newFakeBrowserUseServerWithWorkspace(t, "All done.\nCONFIRMED: Thanks for applying!")
	posting := "https://acme.recruitee.com/o/backend-engineer"
	c := (&Client{fetchers: nil, forms: reader}).WithBrowserUse(newTestBrowserUseExecutor(url))

	result, err := c.Submit(context.Background(), autoapply.Claimed{
		Provider: "recruitee", ExternalID: "acme:1", JobURL: posting,
	}, map[string]string{"first_name": "Ada", "notice_period": "1 month"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusApplied {
		t.Fatalf("result = %+v, want applied", result)
	}
	// The agent is sent the posting URL (the form lives there) and can read the choice's label.
	if task, _ := (*runBody)["task"].(string); !strings.Contains(task, posting) ||
		!strings.Contains(task, `6956749 (the option labelled "1 month")`) {
		t.Errorf("run task missing the posting URL or the choice's label:\n%s", task)
	}
}

// With no cloud agent configured the same plan still parks honestly: reaching a Plan is not
// in itself a submit path.
func TestSubmit_AFullyResolvedStoredFormStillParksWithNoSubmitPath(t *testing.T) {
	reader := &fakeFormReader{found: true, form: applyform.Form{Fields: []applyform.Field{
		{ID: "first_name", Label: "First name", Type: applyform.TypeText, Required: true},
	}}}
	c := &Client{fetchers: nil, forms: reader}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "recruitee"}, map[string]string{"first_name": "Ada"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || result.Reason != reasonSubmissionNotImplemented {
		t.Fatalf("result = %+v, want parked/%s — fully resolved but no executor configured", result, reasonSubmissionNotImplemented)
	}
	if len(result.Unmapped) != 0 {
		t.Errorf("unmapped = %+v, want none — every required field resolved", result.Unmapped)
	}
}

func TestUnscannableFormResult_ParksWhatNoRetryCanChange(t *testing.T) {
	for _, reason := range []unscannableFormReason{reasonCaptchaProtected} {
		result, parked := unscannableFormResult(&unscannableFormError{reason: reason})
		if !parked {
			t.Fatalf("unscannableFormResult(%q): parked = false, want true", reason)
		}
		if result.Status != autoapply.StatusParked || result.Reason != string(reason) {
			t.Errorf("unscannableFormResult(%q) = %+v, want parked/%s", reason, result, reason)
		}
	}
}

// A form that never rendered on the platform's own hosted page is almost always a slow
// render, not a new layout: every one of the forms parked this way in production rendered on
// a second look. It stays an ordinary error so the runner retries it on its budget.
func TestUnscannableFormResult_RetriesAFormThatNeverRendered(t *testing.T) {
	err := fmt.Errorf("render application page: %w", &unscannableFormError{reason: reasonUnrecognizedLayout, pageURL: formPageURL})
	if result, parked := unscannableFormResult(err); parked {
		t.Errorf("unscannableFormResult(unrecognized layout) = %+v, parked = true, want an ordinary retryable error", result)
	}
}

func TestUnscannableFormResult_LeavesAGenuineErrorUnparked(t *testing.T) {
	result, parked := unscannableFormResult(errors.New("net/http: TLS handshake timeout"))
	if parked {
		t.Errorf("unscannableFormResult(plain error) = %+v, parked = true, want an ordinary retryable error", result)
	}
}

func TestMergedFromAPIOnly_SkipsHiddenAndInfoFields(t *testing.T) {
	api := applyform.Form{Fields: []applyform.Field{
		{ID: "keep", Type: applyform.TypeText, Required: true},
		{ID: "gh_src", Type: applyform.TypeHidden},
		{ID: "blurb", Type: applyform.TypeInfo},
	}}

	got := mergedFromAPIOnly(api)

	if len(got) != 1 || got[0].ID != "keep" {
		t.Fatalf("merged = %+v, want only the one answerable field", got)
	}
}

// recordingAtomReader records every ListAtoms call, so a test can prove drafting's
// (expensive: a real grounding read plus an LLM call) path was never entered.
type recordingAtomReader struct {
	calls int
}

func (r *recordingAtomReader) ListAtoms(context.Context, int64) ([]experience.Atom, error) {
	r.calls++
	return nil, nil
}

// Found by code review: Client.resolve ran the full drafting path — a grounding-context DB
// read plus a real, budget-attributed LLM call — for EVERY provider, even Ashby, whose
// result Submit unconditionally discards two lines later ("submission not yet implemented
// for this provider"). Every Ashby attempt with an unmapped field paid for an LLM call
// whose answer could never be used.
func TestClientResolve_SkipsDraftingForAProviderSubmitCannotHandle(t *testing.T) {
	atoms := &recordingAtomReader{}
	c := &Client{atoms: atoms}

	fields := []MergedField{{ID: "q1", Label: "What interests you about this role?", Kind: "text", Required: true}}
	plan, err := c.resolve(context.Background(), autoapply.Claimed{Provider: "ashby"}, fields, map[string]string{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if atoms.calls != 0 {
		t.Errorf("ListAtoms called %d times, want 0 — Ashby can never reach fillAndSubmit, so drafting for it is pure waste", atoms.calls)
	}
	if len(plan.Unmapped) != 1 {
		t.Fatalf("unmapped = %+v, want the deterministic (undrafted) result", plan.Unmapped)
	}
}

func TestDomKindFor_MapsEveryFieldType(t *testing.T) {
	cases := map[applyform.FieldType]string{
		applyform.TypeText:        "text",
		applyform.TypeTextarea:    "textarea",
		applyform.TypeSelect:      "select",
		applyform.TypeMultiSelect: "select",
		applyform.TypeFile:        "file",
		applyform.TypeBoolean:     "checkbox_group",
		applyform.TypeDate:        "text",
		applyform.TypeNumber:      "number",
	}
	for ft, want := range cases {
		if got := domKindFor(ft); got != want {
			t.Errorf("domKindFor(%q) = %q, want %q", ft, got, want)
		}
	}
}

// fakeEntitlement answers the plan question drafting asks, recording that it was asked.
type fakeEntitlement struct {
	err   error
	asked int
}

func (f *fakeEntitlement) RequirePaid(context.Context, int64) (aiplan.Tier, error) {
	f.asked++
	if f.err != nil {
		return aiplan.TierFree, f.err
	}
	return aiplan.TierPro, nil
}

// A candidate whose subscription lapsed after they queued an entry gets no draft call: the
// worker asks the plan right before the model, and a free answer comes back as
// ErrPaymentRequired, which Submit parks with reasonPaidPlanRequired.
func TestClientResolve_RefusesToDraftForALapsedCandidate(t *testing.T) {
	fields := []MergedField{{ID: "q1", Label: "Why do you want to work here?", Kind: "textarea", Required: true}}
	claimed := autoapply.Claimed{Provider: "greenhouse", UserID: 42}

	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	lapsed := &fakeEntitlement{err: aiplan.ErrPaymentRequired}
	agent := &BrowserUseExecutor{spend: &runSpendGuard{}}
	c := &Client{atoms: &recordingAtomReader{}, entitlement: lapsed, browserUse: agent}
	if _, err := c.resolve(context.Background(), claimed, fields, map[string]string{}); !errors.Is(err, aiplan.ErrPaymentRequired) {
		t.Fatalf("resolve for a lapsed candidate: err = %v, want ErrPaymentRequired", err)
	}
	if lapsed.asked != 1 {
		t.Errorf("the plan was asked %d times, want 1", lapsed.asked)
	}

	// A plan that could not be read is not a yes: the attempt fails (and retries) rather
	// than drafting on an entitlement nobody could read.
	unreadable := &fakeEntitlement{err: errors.New("database is down")}
	c = &Client{atoms: &recordingAtomReader{}, entitlement: unreadable, browserUse: agent}
	if _, err := c.resolve(context.Background(), claimed, fields, map[string]string{}); err == nil || errors.Is(err, aiplan.ErrPaymentRequired) {
		t.Fatalf("resolve on an unreadable plan: err = %v, want the read's own error", err)
	}

	// And a client wired with no entitlement at all refuses to draft rather than spending.
	c = &Client{atoms: &recordingAtomReader{}, browserUse: agent}
	if _, err := c.resolve(context.Background(), claimed, fields, map[string]string{}); err == nil {
		t.Fatal("resolve with no entitlement configured drafted anyway")
	}
}

// A posting the platform answers 404 for, with no stored form to stand in, is the same closed
// posting renderedHTML recognises from Greenhouse's error page: it is withdrawn before any
// browser is launched instead of retrying a posting that will never come back.
func TestSubmit_WithdrawsAPostingTheSchemaFetchFoundGone(t *testing.T) {
	gone := &fakeFetcher{err: fmt.Errorf("greenhouse: %w", applyform.ErrPostingGone)}
	c := &Client{fetchers: map[string]applyform.Fetcher{"greenhouse": gone}}

	result, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "greenhouse"}, nil)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Status != autoapply.StatusJobClosed || result.Reason != string(reasonPostingClosed) {
		t.Errorf("result = %+v, want job_closed/%s", result, reasonPostingClosed)
	}
}

// Any other schema-fetch failure (transport, 429, 5xx) stays an ordinary retryable error.
func TestSubmit_RetriesAnyOtherSchemaFetchFailure(t *testing.T) {
	failing := &fakeFetcher{err: errors.New("greenhouse: 503")}
	c := &Client{fetchers: map[string]applyform.Fetcher{"greenhouse": failing}}

	if _, err := c.Submit(context.Background(), autoapply.Claimed{Provider: "greenhouse"}, nil); err == nil {
		t.Fatal("Submit: want an error for a transient schema-fetch failure, got nil")
	}
}
