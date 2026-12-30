package atsapply

import (
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// Greenhouse draws some controls no schema declares: the country picker beside the phone,
// the education and employment blocks, and the consent boxes. Only the page says what they
// ask.

// formSection is the part of such a form a control sits in, read from the class of the
// wrapper the page puts around it.
type formSection int

const (
	sectionNone formSection = iota
	// sectionPhoneCountry is the picker of the phone number's dialling code.
	sectionPhoneCountry
	sectionEducation
	sectionEmployment
)

var sectionClasses = map[string]formSection{
	"phone-input__country": sectionPhoneCountry,
	"education--form":      sectionEducation,
	"employment-form":      sectionEmployment,
}

// phoneCountryLabel is what the phone's picker asks, in words no other form uses for where
// the candidate lives. The candidate's answer is banked under them.
const phoneCountryLabel = "Phone country code"

// historyNames prefix the labels of the two history blocks, which repeat the same words,
// while an answer is banked by the question's words.
var historyNames = map[formSection]string{sectionEducation: "Education", sectionEmployment: "Employment"}

// sectionOf is the section n opens, or current when it opens none.
func sectionOf(n *html.Node, current formSection) formSection {
	for _, class := range strings.Fields(kit.Attr(n, "class")) {
		if s, ok := sectionClasses[class]; ok {
			return s
		}
	}
	return current
}

// labelTexts maps a control's id to the text of its <label for>.
func labelTexts(form *html.Node) map[string]string {
	out := map[string]string{}
	kit.Walk(form, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "label" {
			if id := kit.Attr(n, "for"); id != "" {
				out[id] = shownText(n)
			}
		}
		return true
	})
	return out
}

// shownText is a label's text without its required marker, which the app draws as a hidden
// or classed span.
func shownText(label *html.Node) string {
	var b strings.Builder
	kit.Walk(label, func(n *html.Node) bool {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		return kit.Attr(n, "aria-hidden") != "true" && kit.Attr(n, "class") != "required"
	})
	return strings.TrimRight(strings.Join(strings.Fields(b.String()), " "), " *")
}

// pageLabel is the question a page label asks in section. The phone's picker says "Country",
// so it takes phoneCountryLabel. A history block's label drops "date": answertopic keys every
// "start date" question as when the candidate can start, so "Start date month" would take
// that answer and give its own to it.
func pageLabel(text string, section formSection) string {
	if section == sectionPhoneCountry && text != "" {
		return phoneCountryLabel
	}
	name, ok := historyNames[section]
	if !ok || text == "" {
		return text
	}
	words := slices.DeleteFunc(strings.Fields(text), func(w string) bool { return strings.EqualFold(w, "date") })
	return name + ": " + strings.Join(words, " ")
}
