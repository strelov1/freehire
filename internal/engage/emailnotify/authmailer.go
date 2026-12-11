package emailnotify

import (
	"bytes"
	"context"
	"html/template"

	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/engage/mailtpl"
)

// AuthMailer renders and sends the transactional account mails: sign-up
// verification, password reset, and a company-account claim's work-email code.
// It is Notifier's sibling over the same Sender and satisfies accounts.CodeMailer
// and internal/ingest/employer's claim-mailer port structurally, so neither
// package needs the AWS dependency graph.
//
// The code is never embedded in a link: a mail client or link prefetcher that
// followed it would consume the single-use credential before the human read it.
type AuthMailer struct {
	sender Sender
	from   string
	layout *mailtpl.Layout
}

// NewAuthMailer builds an AuthMailer sending from `from` through sender. baseURL is the
// site origin the branded shell links back to, so a recipient can tell which product
// mailed them.
func NewAuthMailer(sender Sender, from, baseURL string) *AuthMailer {
	return &AuthMailer{sender: sender, from: From(productName, from), layout: mailtpl.New(baseURL)}
}

// codeMail is the data both templates render from.
type codeMail struct {
	Code    string
	Minutes int
}

// codeTTLMinutes mirrors accounts.codeTTL, duplicated to keep the dependency
// one-way; it is a display string, not the enforced deadline.
const codeTTLMinutes = 15

var verificationHTML = template.Must(mailtpl.Partials().New("verify").Parse(`
{{template "p" "Welcome to freehire. Confirm your email address with this code:"}}
{{template "code" .Code}}
{{template "muted" (printf "The code expires in %d minutes." .Minutes)}}
`))

var resetHTML = template.Must(mailtpl.Partials().New("reset").Parse(`
{{template "p" "Someone asked to reset the password on this freehire account. Use this code to set a new one:"}}
{{template "code" .Code}}
{{template "muted" (printf "The code expires in %d minutes." .Minutes)}}
`))

var emailChangeHTML = template.Must(mailtpl.Partials().New("email-change").Parse(`
{{template "p" "Someone asked to move a freehire account to this address. Confirm it with this code:"}}
{{template "code" .Code}}
{{template "muted" (printf "The code expires in %d minutes." .Minutes)}}
`))

// emailChangedHTML carries no code and never names the new address: the old mailbox may
// no longer be the member's, and telling it where the account went would hand that over.
var emailChangedHTML = template.Must(mailtpl.Partials().New("email-changed").Parse(`
{{template "p" "The email address on your freehire account was just changed, so we will no longer write to this one."}}
{{template "p" "If you did this, there is nothing else to do."}}
{{template "muted" "If you did not, write to hello@freehire.me from this address and we will help you get the account back."}}
`))

// signInHTML is the same mail for a new and an existing account: the request must not tell
// whether the address is registered, and neither may what arrives in the mailbox.
var signInHTML = template.Must(mailtpl.Partials().New("sign-in").Parse(`
{{template "p" "Use this code to sign in to freehire:"}}
{{template "code" .Code}}
{{template "muted" (printf "The code expires in %d minutes." .Minutes)}}
`))

var employerClaimHTML = template.Must(mailtpl.Partials().New("employer-claim").Parse(`
{{template "p" "Confirm this work email to manage your company's profile and publish vacancies on freehire:"}}
{{template "code" .Code}}
{{template "muted" (printf "The code expires in %d minutes." .Minutes)}}
`))

// SendVerificationCode mails a sign-up verification code.
func (m *AuthMailer) SendVerificationCode(ctx context.Context, email, code string) error {
	return m.send(ctx, email, "Confirm your freehire email", verificationHTML, code, mailtpl.Body{
		Preheader: "Your freehire confirmation code",
		Heading:   "Confirm your email address",
		Footer:    "If you did not create a freehire account, ignore this message — an account is never created without the code.",
	},
		"Confirm your email address with this code: "+code+
			"\nIt expires in 15 minutes. If you did not create an account, ignore this message.")
}

// SendPasswordResetCode mails a password-reset code.
func (m *AuthMailer) SendPasswordResetCode(ctx context.Context, email, code string) error {
	return m.send(ctx, email, "Reset your freehire password", resetHTML, code, mailtpl.Body{
		Preheader: "Your freehire password-reset code",
		Heading:   "Reset your password",
		Footer:    "If this was not you, ignore this message — your password has not changed.",
	},
		"Use this code to set a new password: "+code+
			"\nIt expires in 15 minutes. If this was not you, ignore this message — your password has not changed.")
}

// SendSignInCode mails a passwordless sign-in code.
func (m *AuthMailer) SendSignInCode(ctx context.Context, email, code string) error {
	return m.send(ctx, email, "Your freehire sign-in code", signInHTML, code, mailtpl.Body{
		Preheader: "Your freehire sign-in code",
		Heading:   "Sign in to freehire",
		Footer:    "If this was not you, ignore this message — nobody can sign in without the code.",
	},
		"Use this code to sign in to freehire: "+code+
			"\nIt expires in 15 minutes. If this was not you, ignore this message.")
}

// SendEmailChangeCode mails the code that confirms a NEW account address.
func (m *AuthMailer) SendEmailChangeCode(ctx context.Context, email, code string) error {
	return m.send(ctx, email, "Confirm your new freehire email", emailChangeHTML, code, mailtpl.Body{
		Preheader: "Your freehire email-change code",
		Heading:   "Confirm your new email address",
		Footer:    "If this was not you, ignore this message — the account does not move without the code.",
	},
		"Confirm this address for your freehire account with this code: "+code+
			"\nIt expires in 15 minutes. If this was not you, ignore this message.")
}

// SendEmailChangedNotice tells the account's PREVIOUS address that it was replaced.
func (m *AuthMailer) SendEmailChangedNotice(ctx context.Context, email string) error {
	return m.send(ctx, email, "Your freehire email was changed", emailChangedHTML, "", mailtpl.Body{
		Preheader: "The email on your freehire account was changed",
		Heading:   "Your email address was changed",
	},
		"The email address on your freehire account was just changed, so we will no longer write to this one."+
			"\nIf you did not do this, write to hello@freehire.me from this address and we will help you get the account back.")
}

// SendClaimVerificationCode mails a company-account claim's work-email verification code —
// distinct copy from SendVerificationCode's account-signup wording, since the two confirm
// different things (the account's own email vs. a claimed company's work email).
func (m *AuthMailer) SendClaimVerificationCode(ctx context.Context, email, code string) error {
	return m.send(ctx, email, "Confirm your work email for freehire", employerClaimHTML, code, mailtpl.Body{
		Preheader: "Your freehire employer verification code",
		Heading:   "Confirm your work email",
		Footer:    "If you did not request this, ignore this message — no company claim is completed without the code.",
	},
		"Confirm this work email to manage your company's profile and publish vacancies on freehire: "+code+
			"\nIt expires in 15 minutes. If you did not request this, ignore this message.")
}

// send renders the body, wraps it in the branded shell, and delivers both parts
// through the transport.
func (m *AuthMailer) send(ctx context.Context, email, subject string, tpl *template.Template, code string, body mailtpl.Body, text string) error {
	var content bytes.Buffer
	if err := tpl.Execute(&content, codeMail{Code: code, Minutes: codeTTLMinutes}); err != nil {
		return err
	}
	body.Content = template.HTML(content.String()) //nolint:gosec // rendered by the trusted template above, which escaped the code in context
	// GroupEssential and no unsubscribe URL (the transport enforces the pair): a
	// code requested seconds ago has no setting that would stop it.
	return m.sender.Send(ctx, Message{
		From:    m.from,
		To:      email,
		Subject: subject,
		HTML:    m.layout.Render(body),
		Text:    text,
		Group:   emailprefs.GroupEssential,
	})
}
