package applyform

import (
	"context"
	"strings"

	"golang.org/x/net/html"
)

// The offers API the crawl reads states none of the "Legal Agreements" a Recruitee
// application form makes a candidate tick; only the offer page renders them, each as a
// checkbox named candidate.agreements.N.consent and labelled by its text. Without them a
// submission stops on a box nobody asked the candidate about.

const (
	recruiteeAgreementPrefix = "candidate.agreements."
	recruiteeAgreementSuffix = ".consent"
)

// RecruiteeAgreements reads the agreement checkboxes off a Recruitee offer page, in page
// order.
func RecruiteeAgreements(doc *html.Node) []Field {
	byID := map[string]*html.Node{}
	var boxes []*html.Node
	for _, n := range descendants(doc) {
		if id := attr(n, "id"); id != "" {
			byID[id] = n
		}
		name := attr(n, "name")
		if n.Data == "input" && attr(n, "type") == "checkbox" &&
			strings.HasPrefix(name, recruiteeAgreementPrefix) && strings.HasSuffix(name, recruiteeAgreementSuffix) {
			boxes = append(boxes, n)
		}
	}

	var fields []Field
	for _, box := range boxes {
		var text strings.Builder
		for _, id := range strings.Fields(attr(box, "aria-labelledby")) {
			if n, ok := byID[id]; ok {
				text.WriteString(blockText(n) + " ")
			}
		}
		label := strings.Join(strings.Fields(text.String()), " ")
		if label == "" {
			// Asked by its field name, the answer would be banked for every employer's box.
			continue
		}
		fields = append(fields, Field{
			ID:       attr(box, "name"),
			Label:    label,
			Type:     TypeBoolean,
			RawType:  "agreement",
			Required: HasAttr(box, "required"),
		})
	}
	return fields
}

// blockText is textOf with a space where a block ends, so two paragraphs do not run
// together.
func blockText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		switch n.Data {
		case "p", "li", "br", "div":
			b.WriteByte(' ')
		}
	}
	walk(n)
	return b.String()
}

// PageFields reads what a posting's own page asks that its published schema does not state.
// Only Recruitee needs it; for any other platform, or with no URL, it asks nothing and
// makes no request.
func PageFields(ctx context.Context, t Transport, provider, pageURL string) ([]Field, error) {
	if provider != "recruitee" || pageURL == "" {
		return nil, nil
	}
	doc, err := t.GetHTML(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	return RecruiteeAgreements(doc), nil
}
