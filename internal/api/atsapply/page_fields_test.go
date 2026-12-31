package atsapply

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

const agreementPage = `<html><body><form id="offer-application-form">
  <input required="" type="checkbox" aria-labelledby="a" name="candidate.agreements.0.consent">
  <div id="a"><p>I agree to the privacy statement.</p></div>
</form></body></html>`

// offerPages is a Transport that only answers GetHTML.
type offerPages struct {
	applyform.Transport
	page string
	err  error
}

func (o offerPages) GetHTML(context.Context, string) (*html.Node, error) {
	if o.err != nil {
		return nil, o.err
	}
	return html.Parse(strings.NewReader(o.page))
}

func storedRecruiteeForm() *fakeFormReader {
	return &fakeFormReader{found: true, form: applyform.Form{Provider: "recruitee", Fields: []applyform.Field{
		{ID: "email", Label: "Email", Type: applyform.TypeText, Required: true},
	}}}
}

func pendingLabels(p autoapply.PreviewResult) []string {
	var labels []string
	for _, f := range p.Preview.Pending {
		labels = append(labels, f.Label)
	}
	return labels
}

func TestPreviewClient_AsksTheAgreementsOnTheRecruiteeOfferPage(t *testing.T) {
	p := &PreviewClient{forms: storedRecruiteeForm(), pages: offerPages{page: agreementPage}}

	got, err := p.Preview(context.Background(), recruiteeClaim, map[string]string{"email": "ada@acme.example"})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if want := []string{"I agree to the privacy statement."}; !slices.Equal(pendingLabels(got), want) {
		t.Errorf("pending = %q, want %q", pendingLabels(got), want)
	}
}

func TestPreviewClient_TicksARecruiteePrivacyAgreementUnderTheStandingConsent(t *testing.T) {
	p := &PreviewClient{forms: storedRecruiteeForm(), pages: offerPages{page: agreementPage}}

	got, err := p.Preview(context.Background(), recruiteeClaim, map[string]string{"email": "ada@acme.example", "privacy_consent": "yes"})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(got.Preview.Pending) != 0 || len(got.Preview.Fields) != 2 {
		t.Errorf("preview = %+v, want the email and the ticked agreement", got.Preview)
	}
}

func TestSubmit_ParksOnARecruiteeAgreementNothingAnswers(t *testing.T) {
	c := &Client{forms: storedRecruiteeForm(), pages: offerPages{page: agreementPage}}

	got, err := c.Submit(context.Background(), recruiteeClaim, map[string]string{"email": "ada@acme.example"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got.Status != autoapply.StatusParked || len(got.Unmapped) != 1 || got.Unmapped[0].ID != "candidate.agreements.0.consent" {
		t.Errorf("result = %+v, want parked on the agreement", got)
	}
}

// A page that cannot be read leaves the captured form as it was: the attempt is no worse off
// than before the page was asked.
func TestPreviewClient_KeepsTheStoredFormWhenTheOfferPageFails(t *testing.T) {
	p := &PreviewClient{forms: storedRecruiteeForm(), pages: offerPages{err: errors.New("blocked")}}

	got, err := p.Preview(context.Background(), recruiteeClaim, map[string]string{"email": "ada@acme.example"})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if got.Parked || len(got.Preview.Pending) != 0 || len(got.Preview.Fields) != 1 {
		t.Errorf("result = %+v, want the stored form's preview", got)
	}
}

func TestPageFieldsAreNotAskedTwice(t *testing.T) {
	form := applyform.Form{Fields: []applyform.Field{{ID: "candidate.agreements.0.consent", Label: "Stored", Type: applyform.TypeBoolean}}}
	got := withPageFields(context.Background(), offerPages{page: agreementPage}, recruiteeClaim, form)
	if len(got.Fields) != 1 || got.Fields[0].Label != "Stored" {
		t.Errorf("fields = %+v, want the stored field alone", got.Fields)
	}
}
