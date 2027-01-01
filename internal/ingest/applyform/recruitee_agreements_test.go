package applyform

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// A trimmed stand-in for the "Legal Agreements" block a Recruitee offer page renders, with
// invented texts: each agreement is a hidden id, a checkbox named by its position, and the
// text the checkbox is labelled by.
const recruiteeAgreementsPage = `<html><body>
<form id="offer-application-form">
  <section data-testid="segment-legal-agreements"><fieldset><legend>Legal Agreements</legend><div>
    <div>
      <input type="hidden" name="candidate.agreements.0.agreementId" value="11"/>
      <input required="" type="checkbox" aria-labelledby="agreement-a" name="candidate.agreements.0.consent" value="false"/>
      <div id="agreement-a"><span aria-hidden="true"></span><div><p><span>I agree to the </span><a href="/privacy"><span>privacy statement</span></a><span>.</span></p></div></div>
    </div>
    <div>
      <input type="hidden" name="candidate.agreements.1.agreementId" value="12"/>
      <input type="checkbox" aria-labelledby="agreement-b" name="candidate.agreements.1.consent" value="false"/>
      <div id="agreement-b"><p>Keep my details for later.</p><p>I can withdraw at any time.</p></div>
    </div>
  </div></fieldset></section>
  <input type="checkbox" name="candidate.somethingElse" aria-labelledby="agreement-b"/>
</form>
</body></html>`

func parsedPage(t *testing.T, page string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return doc
}

func TestRecruiteeAgreements(t *testing.T) {
	got := RecruiteeAgreements(parsedPage(t, recruiteeAgreementsPage))
	want := []Field{
		{ID: "candidate.agreements.0.consent", Label: "I agree to the privacy statement.", Type: TypeBoolean, RawType: "agreement", Required: true},
		{ID: "candidate.agreements.1.consent", Label: "Keep my details for later. I can withdraw at any time.", Type: TypeBoolean, RawType: "agreement"},
	}
	if !slices.EqualFunc(got, want, func(a, b Field) bool {
		return a.ID == b.ID && a.Label == b.Label && a.Type == b.Type && a.RawType == b.RawType && a.Required == b.Required
	}) {
		t.Errorf("RecruiteeAgreements =\n%+v\nwant\n%+v", got, want)
	}
}

func TestRecruiteeAgreements_NoneOnAPageWithoutTheBlock(t *testing.T) {
	got := RecruiteeAgreements(parsedPage(t, `<html><body><form><input type="checkbox" name="candidate.phone"/></form></body></html>`))
	if len(got) != 0 {
		t.Errorf("RecruiteeAgreements = %+v, want none", got)
	}
}

// A box whose text cannot be read is left out: asked by its field name, the answer would be
// banked under a question every employer shares.
func TestRecruiteeAgreements_LabelledByTwoElementsOrByNone(t *testing.T) {
	got := RecruiteeAgreements(parsedPage(t, `<html><body><form>
		<input required="" type="checkbox" aria-labelledby="t a" name="candidate.agreements.0.consent">
		<span id="t">Privacy.</span><div id="a"><p>I have read the notice.</p></div>
		<input required="" type="checkbox" aria-labelledby="gone" name="candidate.agreements.1.consent">
		<input required="" type="checkbox" name="candidate.agreements.2.consent">
	</form></body></html>`))
	if len(got) != 1 || got[0].Label != "Privacy. I have read the notice." {
		t.Errorf("RecruiteeAgreements = %+v, want the one readable box", got)
	}
}

// pageTransport serves one page to GetHTML and records what was asked.
type pageTransport struct {
	Transport
	page  string
	err   error
	asked []string
}

func (p *pageTransport) GetHTML(_ context.Context, url string) (*html.Node, error) {
	p.asked = append(p.asked, url)
	if p.err != nil {
		return nil, p.err
	}
	return html.Parse(strings.NewReader(p.page))
}

func TestPageFields_ReadsTheRecruiteeOfferPage(t *testing.T) {
	tr := &pageTransport{page: recruiteeAgreementsPage}
	got, err := PageFields(context.Background(), tr, "recruitee", "https://careers.acme.example/o/engineer")
	if err != nil {
		t.Fatalf("PageFields: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("PageFields = %+v, want the two agreements", got)
	}
	if !slices.Equal(tr.asked, []string{"https://careers.acme.example/o/engineer"}) {
		t.Errorf("asked %v, want the offer page once", tr.asked)
	}
}

func TestPageFields_AsksNothingForOtherPlatformsOrNoURL(t *testing.T) {
	tr := &pageTransport{page: recruiteeAgreementsPage}
	for _, c := range []struct{ provider, url string }{
		{"greenhouse", "https://careers.acme.example/o/engineer"},
		{"recruitee", ""},
	} {
		if got, err := PageFields(context.Background(), tr, c.provider, c.url); err != nil || len(got) != 0 {
			t.Errorf("PageFields(%s, %q) = %v, %v, want nothing", c.provider, c.url, got, err)
		}
	}
	if len(tr.asked) != 0 {
		t.Errorf("asked %v, want no request", tr.asked)
	}
}

func TestPageFields_ReturnsTheFetchError(t *testing.T) {
	boom := errors.New("boom")
	_, err := PageFields(context.Background(), &pageTransport{err: boom}, "recruitee", "https://careers.acme.example/o/engineer")
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want the fetch error", err)
	}
}
