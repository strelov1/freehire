package applyform

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// Teamtailor, like Lever, publishes its form as a rendered page: the posting's own URL plus
// /applications/new, on whatever host serves the posting — a company's own domain as often as
// a *.teamtailor.com one. Nothing about it is structured data, so this file reads markup.

// teamtailorSkip are the form's remaining non-questions once hidden inputs are dropped by
// their type: the submit button (an <input type=submit>).
var teamtailorSkip = map[string]bool{"commit": true}

// FromTeamtailor captures the application form rendered on a Teamtailor apply page.
func FromTeamtailor(doc *html.Node) Form {
	form := Form{Provider: "teamtailor"}
	for _, n := range descendants(doc) {
		if n.Data == "form" && attr(n, "id") == "job-application-form" {
			form.Fields = teamtailorFields(n)
			break
		}
	}
	return form
}

// teamtailorFields groups the form's controls by submit name, in document order: a choice
// question is several radios sharing one name, and read one by one it would be a question
// per alternative.
func teamtailorFields(form *html.Node) []Field {
	var order []string
	byName := map[string][]*html.Node{}
	for _, c := range descendants(form) {
		if c.Data != "input" && c.Data != "select" && c.Data != "textarea" {
			continue
		}
		name := attr(c, "name")
		if name == "" || teamtailorSkip[name] {
			continue
		}
		// A hidden control is not a question — the platform fills it itself (each question
		// block carries two: its question id and its picked-question id). The one exception
		// is a dropzone's own URL input, which is also disabled: Teamtailor serves no
		// <input type=file> in the page (JavaScript creates it once the dropzone
		// initializes), and that hidden input is what later receives the uploaded file's
		// remote URL. Skipping it would drop the upload from the form entirely.
		if (attr(c, "type") == "hidden" || attr(c, "disabled") != "") && !teamtailorDropzoneInput(c) {
			continue
		}
		if _, seen := byName[name]; !seen {
			order = append(order, name)
		}
		byName[name] = append(byName[name], c)
	}

	var fields []Field
	for _, name := range order {
		group := byName[name]
		// The unchecked half of a consent pair is hidden and was dropped above, so a group
		// is either one control or the radios of one question; its first control decides
		// the kind.
		node := group[0]
		f := Field{ID: name, Label: teamtailorLabel(node), Required: teamtailorRequired(node)}
		f.Type, f.RawType, f.Options = teamtailorControl(group, node)
		fields = append(fields, f)
	}
	return fields
}

func teamtailorDropzoneInput(n *html.Node) bool {
	return attr(n, "data-forms--inputs--upload-preview-target") == "urlInput"
}

// teamtailorControl reads a group of same-named controls into a kind and its options. node
// is the control that decides the kind.
func teamtailorControl(group []*html.Node, node *html.Node) (FieldType, string, []Option) {
	if teamtailorDropzoneInput(group[0]) {
		return TypeFile, "file", nil
	}
	kind := attr(node, "type")
	// A radio group is the multi-input case: each alternative submits its own value, and the
	// text a candidate reads is a sibling <label for> rather than the input's own content.
	if len(group) > 1 && attr(group[0], "type") == "radio" {
		opts := make([]Option, 0, len(group))
		for _, in := range group {
			opts = append(opts, Option{Label: teamtailorOptionLabel(in), Value: attr(in, "value")})
		}
		// A yes/no question is the two-alternative case; its submit name says so
		// ([boolean]), and its options are kept like any choice's.
		if strings.HasSuffix(attr(group[0], "name"), "[boolean]") {
			return TypeBoolean, "radio", opts
		}
		return TypeSelect, "radio", opts
	}
	switch node.Data {
	case "textarea":
		return TypeTextarea, "textarea", nil
	case "select":
		return TypeSelect, "select", selectOptions(node)
	}
	switch kind {
	case "checkbox":
		// Ticked, the box submits its own value attribute; unticked, nothing. That is the
		// one answer it can give, so it is the one option offered.
		return TypeBoolean, kind, []Option{{Label: attr(node, "value"), Value: attr(node, "value")}}
	case "file":
		return TypeFile, kind, nil
	case "number":
		return TypeNumber, kind, nil
	case "date":
		return TypeDate, kind, nil
	}
	return TypeText, kind, nil
}

// teamtailorLabel finds the question as the employer wrote it. An employer question sits in
// a fieldset whose <legend> is the question — its radios have <label for> elements of their
// own reading "Yes" and "No", so the legend is read first. A standard field has a
// <label for> of its own. The required marker and the screen-reader "Required" beside it
// are dropped, the same way blockLabel drops Lever's.
func teamtailorLabel(node *html.Node) string {
	for p := node.Parent; p != nil; p = p.Parent {
		if p.Data == "fieldset" {
			for _, l := range descendants(p) {
				if l.Data == "legend" {
					return tidyLabel(teamtailorVisibleText(l))
				}
			}
		}
	}
	if l := teamtailorLabelFor(node); l != nil {
		return tidyLabel(teamtailorVisibleText(l))
	}
	return ""
}

// teamtailorRequired reads the requirement from the control's own question block, and for a
// standard field from the marker in its label.
func teamtailorRequired(node *html.Node) bool {
	for p := node.Parent; p != nil; p = p.Parent {
		if v := attr(p, "data-question-mandatory"); v != "" {
			return v == "true"
		}
		if p.Data == "form" {
			break
		}
	}
	l := teamtailorLabelFor(node)
	if l == nil {
		return false
	}
	for _, n := range descendants(l) {
		if attr(n, "data-asterisk") != "" {
			return true
		}
	}
	return false
}

// teamtailorLabelFor returns the <label for> pointing at the control, searching to the
// enclosing form.
func teamtailorLabelFor(node *html.Node) *html.Node {
	id := attr(node, "id")
	if id == "" {
		return nil
	}
	var scope *html.Node
	for p := node; p != nil; p = p.Parent {
		scope = p
		if p.Data == "form" {
			break
		}
	}
	for _, l := range descendants(scope) {
		if l.Data == "label" && attr(l, "for") == id {
			return l
		}
	}
	return nil
}

// teamtailorVisibleText is the text a sighted candidate reads from an element: the required
// marker (<sup data-asterisk>) and the screen-reader "Required" announcement are not it.
func teamtailorVisibleText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Data == "sup" || hasClass(c, "sr-only") {
				continue
			}
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// teamtailorOptionLabel reads the text presented beside a radio input, which is what a
// candidate reads — the input itself carries only the submit value.
func teamtailorOptionLabel(in *html.Node) string {
	for c := in.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Data == "label" {
			return strings.TrimSpace(textOf(c))
		}
	}
	return attr(in, "value")
}

// teamtailorApplicationPath is the form page's path under a posting's own URL.
const teamtailorApplicationPath = "/applications/new"

// TeamtailorFormURL derives the form page from the posting's own URL: its scheme and host
// as stored (a company's career site on its own domain serves the same form as the
// *.teamtailor.com tenant), and the path up to the posting id, so a slug the employer may
// reword cannot break it. The board in the external id is the tenant, not the host, and
// cannot be used to build the address.
//
// The posting path must be /jobs/<id> and the id must be the posting id it is handed —
// a mismatch means the stored URL is not this posting's, and no address is derived rather
// than opening some other page. Exported because internal/api/atsapply hands the SAME
// address to the cloud agent (agentTargetURL); a second copy of the rule could send the
// agent to a different page than the one whose schema was resolved.
func TeamtailorFormURL(postingURL, postingID string) (string, bool) {
	u, err := url.Parse(postingURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	m := teamtailorPostingPath.FindStringSubmatch(u.Path)
	if m == nil || m[1] != postingID {
		return "", false
	}
	return "https://" + u.Host + "/jobs/" + postingID + teamtailorApplicationPath, true
}

// teamtailorPostingPath matches a posting's path up to its id: /jobs/<id> with an optional
// slug after a dash.
var teamtailorPostingPath = regexp.MustCompile(`^/jobs/([0-9]+)(?:-[^/]*)?/?$`)

type teamtailorFetcher struct{ http Transport }

func (f teamtailorFetcher) Fetch(ctx context.Context, c Claimed) (Form, error) {
	_, postingID, _ := splitBoardPosting(c.ExternalID)
	formURL, ok := TeamtailorFormURL(c.URL, postingID)
	if !ok {
		return Form{}, fmt.Errorf("teamtailor: posting %s: its URL is not a /jobs/%s posting, so no form address was derived", c.ExternalID, postingID)
	}
	doc, err := f.http.GetHTML(ctx, formURL)
	if err != nil {
		return Form{}, fmt.Errorf("teamtailor: fetch form for %s: %w", postingID, asGone(err))
	}
	form := FromTeamtailor(doc)
	// A page that parsed to nothing is not a form. Every application carries at least a name
	// and an email, so an empty parse means the markup moved rather than that this employer
	// asks for nothing — and storing it would say the opposite.
	if len(form.Fields) == 0 {
		return Form{}, fmt.Errorf("teamtailor: no form found on the apply page for posting %s", postingID)
	}
	return form, nil
}
