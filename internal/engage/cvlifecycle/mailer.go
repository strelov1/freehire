package cvlifecycle

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"net/url"

	"github.com/strelov1/freehire/internal/engage/emailnotify"
	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/engage/foundermail"
	"github.com/strelov1/freehire/internal/engage/mailtpl"
)

// Mailer renders and sends the letters.
type Mailer struct {
	*foundermail.Mailer
}

// NewMailer builds a Mailer. replyTo is the human inbox that answers: the letters ask for
// a reply, so the caller refuses to run without one.
func NewMailer(sender emailnotify.Sender, from, replyTo, baseURL string, links *emailprefs.Links) *Mailer {
	return &Mailer{foundermail.New(sender, from, replyTo, baseURL, links)}
}

// Send implements Sender: it delivers one composed letter, tagged with the step's campaign
// so SES engagement tracking reports each letter on its own.
func (m *Mailer) Send(ctx context.Context, letter Letter, userID int64, to string) error {
	unsubscribe, err := m.Unsubscribe(userID)
	if err != nil {
		return fmt.Errorf("cvlifecycle: unsubscribe link for user %d: %w", userID, err)
	}
	mail, err := m.render(letter, unsubscribe)
	if err != nil {
		return err
	}
	mail.Campaign = letter.Step.Campaign()
	return m.Mailer.Send(ctx, to, unsubscribe, mail)
}

func (s spec) footerText() template.HTML {
	if s.footer != "" {
		return s.footer
	}
	return "You’re getting this because you uploaded a CV to freehire."
}

// data is what the body templates render from. Everything that came from an account
// (skill names, check wording) reaches the markup as a field of this struct, so
// html/template escapes it; no template is ever built from those strings.
type data struct {
	Overall, Potential int
	Gaps, Keywords     []string
	Percent            int16
	Code               string
	ReportURL          string
	TailorURL          string
	OfferURL           string
	PortraitURL        string
	LinkedInIcon       string
	LinkedInURL        string

	// The paywall letter: what the account tried (Attempt names the posting when the hit
	// had one, AttemptGeneric never does, for the subject) and where to go next.
	Attempt, AttemptGeneric string
	PricingURL              string
	JobURL, JobLabel        string
}

func (m *Mailer) data(l Letter) (data, error) {
	d := data{
		Overall: l.Overall, Potential: l.Potential, Gaps: l.Gaps, Keywords: l.Keywords,
		ReportURL:    m.BaseURL + "/my/profile/cv-readiness?utm_source=email&utm_medium=email",
		TailorURL:    m.BaseURL + "/features/tailor?utm_source=email&utm_medium=email",
		PortraitURL:  m.BaseURL + "/ilya.jpg",
		LinkedInIcon: m.BaseURL + "/email-icon-linkedin.png",
		LinkedInURL:  mailtpl.LinkedInURL,
	}
	if l.Step == StepPaywall {
		if l.Paywall == nil {
			return data{}, fmt.Errorf("cvlifecycle: step %d needs the paywall hit it answers", l.Step)
		}
		d.AttemptGeneric, d.Attempt = l.Paywall.described()
		d.PricingURL = m.BaseURL + "/pricing?utm_source=email&utm_medium=email"
		if l.Paywall.JobSlug != "" {
			d.JobURL = m.BaseURL + "/jobs/" + url.PathEscape(l.Paywall.JobSlug) + "?utm_source=email&utm_medium=email"
			d.JobLabel = l.Paywall.posting()
		}
	}
	if l.Step == StepOffer {
		// A letter that states a discount must have one confirmed by the promo service;
		// there is no honest version of this letter without it.
		if l.Offer == nil || l.Offer.Code == "" || l.Offer.Percent <= 0 {
			return data{}, fmt.Errorf("cvlifecycle: step %d needs a confirmed offer", l.Step)
		}
		d.Percent = l.Offer.Percent
		d.Code = l.Offer.Code
		d.OfferURL = m.BaseURL + "/pricing?utm_source=email&utm_medium=email&promo=" + url.QueryEscape(l.Offer.Code)
	}
	return d, nil
}

func (m *Mailer) render(l Letter, unsubscribe string) (emailnotify.Message, error) {
	spec, ok := specs[l.Step]
	if !ok {
		return emailnotify.Message{}, fmt.Errorf("cvlifecycle: unknown step %d", l.Step)
	}
	d, err := m.data(l)
	if err != nil {
		return emailnotify.Message{}, err
	}
	var body bytes.Buffer
	if err := spec.body.Execute(&body, d); err != nil {
		return emailnotify.Message{}, fmt.Errorf("cvlifecycle: rendering step %d: %w", l.Step, err)
	}
	html := m.Layout.Render(mailtpl.Body{
		Preheader:      spec.preheader(d),
		Heading:        spec.heading,
		Content:        template.HTML(body.String()), //nolint:gosec // html/template output: every account-derived value was escaped as a field of data
		Footer:         spec.footerText(),
		UnsubscribeURL: unsubscribe,
	})
	text := spec.text(d) + "\n— Ilya Strelov, building freehire\n" + mailtpl.LinkedInURL + "\n" + emailprefs.TextFooter(unsubscribe)
	return emailnotify.Message{Subject: spec.subject(d), HTML: html, Text: text}, nil
}
