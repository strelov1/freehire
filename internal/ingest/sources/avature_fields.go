package sources

import (
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/htmltext"
)

// The names tenants give the sidebar facts. Avature lets each tenant label its own fields, so every
// list holds the labels live portals used on 2026-12-25, the most specific first.
var (
	avaturePlaceLabels = []string{
		"Location(s)", "Locations", "Location", "Job Location", "Advertised Location", "Duty Station(s)",
		"Preferred Location", "Office Location", "AESC Office Location",
		"Additional office locations", // Macquarie's only place field; its page hides the label
	}
	avatureWorkModeLabels = []string{
		"Work Model", "Work Mode", "Workplace Type", "Workplace", "Working Arrangement", "Work Location Type", "Remote Type", "Work Type",
	}
	avaturePostedLabels = []string{
		"Date Posted", "Posted Date", "Posting Date", "Job Posting Date", "Date Published", "Published Date", "Posted",
		"Creation Date", "Date",
	}

	// avaturePlaceParts are the labels of a place stated in parts, smallest first.
	avaturePlaceParts = [][]string{{"City", "City/town", "Province/City"}, {"State", "Region"}, {"Country", "Country/Region"}}
)

// avatureLD is the schema.org posting that about a third of the tenants add to the page. Metro Bank and
// Delta's technology hub state the ad itself only there.
type avatureLD struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	DatePosted  string       `json:"datePosted"`
	JobLocation schemaPlaces `json:"jobLocation"`
}

// avatureLocation reads the posting's place, the most exact statement first: a schema.org address that
// names more than the country, an inline value (EA: "<strong>Locations</strong>: Austin"), a field per
// part, one field. Beside a city field the single one holds a street (Salt) or a hotel (Rosewood).
func avatureLocation(root *html.Node, ld avatureLD) string {
	address := distinctJoin(ld.JobLocation, "; ", func(p schemaPlace) string {
		return distinctJoin([]string{p.Address.AddressLocality, p.Address.AddressRegion, p.Address.AddressCountry}, ", ", strings.TrimSpace)
	})
	if slices.ContainsFunc(ld.JobLocation, func(p schemaPlace) bool {
		return p.Address.AddressLocality != "" || p.Address.AddressRegion != ""
	}) {
		return address
	}
	if v := avatureLabeledValue(root, "Locations"); v != "" {
		return v
	}
	parts := distinctJoin(avaturePlaceParts, ", ", func(labels []string) string { return avatureFirstField(root, labels) })
	if avatureFirstField(root, avaturePlaceParts[0]) != "" {
		return parts
	}
	return firstNonEmpty(avatureFirstField(root, avaturePlaceLabels), parts, address)
}

// avatureTitlePlace reads the place from the page's title, "<posting> - <place> - <id> - <site>", the
// only place on the pages of Optavise and LaplandUK.
func avatureTitlePlace(root *html.Node, posting, id string) string {
	page := firstByTag(root, "title")
	if page == nil {
		return ""
	}
	rest, titled := strings.CutPrefix(collapseSpace(textContent(page)), collapseSpace(posting)+" - ")
	place, _, numbered := strings.Cut(rest, " - "+id)
	if !titled || !numbered {
		return ""
	}
	return place
}

// avatureListedPlaces maps the postings of a search page to the places it states beside them. For some
// tenants that is the only place there is (UCLA Health, Regis).
func avatureListedPlaces(root *html.Node) map[string]string {
	places := map[string]string{}
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "article" {
			return true
		}
		id, place := "", ""
		walk(n, func(c *html.Node) bool {
			if id == "" {
				id = avatureJobID(Attr(c, "href"))
			}
			if place == "" && (HasClass(c, "list-item-location") || HasClass(c, "list--location")) {
				place = avatureValueText(c)
			}
			return true
		})
		places[id] = place
		return false
	})
	return places
}

// avatureStatedWorkMode returns the first work-mode field with a recognized value, "" when none
// states one.
func avatureStatedWorkMode(root *html.Node) string {
	for _, label := range avatureWorkModeLabels {
		if mode := avatureWorkMode(avatureFieldValue(root, label)); mode != "" {
			return mode
		}
	}
	return ""
}

// avaturePostedAt reads the publication date a page states, in the formats tenants chose, else the
// schema.org one. A numeric date counts only when its day is past 12: nothing on the page says whether
// the month or the day comes first. parseLayout drops a date ahead of now, which Unifi gives some
// postings.
func avaturePostedAt(root *html.Node, ld avatureLD) *time.Time {
	stated := avatureFirstField(root, avaturePostedLabels)
	for _, layout := range []string{"2-Jan-2006", "Monday, January 2, 2006"} {
		if t := parseLayout(layout, stated); t != nil {
			return t
		}
	}
	numeric := strings.ReplaceAll(stated, "-", "/")
	for _, layout := range []string{"1/2/2006", "2/1/2006"} {
		if t := parseLayout(layout, numeric); t != nil && t.Day() > 12 {
			return t
		}
	}
	return parseRFC3339OrDate(ld.DatePosted)
}

// avatureBody returns the ad's markup: Avature's field blocks, else what a tenant's own layout marks as
// the schema.org description, one block per section (NVA, Liberty Mutual, BCG Platinion).
func avatureBody(root *html.Node, ld avatureLD) string {
	if body := avatureDescription(root); body != "" {
		return body
	}
	var sections []string
	for _, n := range findItemprops(root, "description") {
		if section := innerHTML(n); strings.TrimSpace(htmltext.ToTextFull(sanitizeHTML(section))) != "" {
			sections = append(sections, section)
		}
	}
	if len(sections) > 0 {
		return strings.Join(sections, "\n")
	}
	return UnescapeEncodedHTML(ld.Description)
}

// avatureFirstField returns the first non-empty fact among labels.
func avatureFirstField(root *html.Node, labels []string) string {
	for _, label := range labels {
		if v := firstNonEmpty(avatureFieldValue(root, label), avatureMarkedValue(root, label)); v != "" {
			return v
		}
	}
	return ""
}

// avatureMarkedValue reads a fact from a page laid out without Avature's field blocks, which marks it
// with data-map="item-title" and "item-value" (NVA, Liberty Mutual) or with the classes fieldSetLabel
// and fieldSetValue (BCG Platinion).
func avatureMarkedValue(root *html.Node, label string) string {
	var title, value string
	walk(root, func(n *html.Node) bool {
		if value != "" {
			return false
		}
		switch mark := Attr(n, "data-map"); {
		case mark == "item-title" || HasClass(n, "fieldSetLabel"):
			title = strings.TrimRight(textContent(n), ": ")
		case (mark == "item-value" || HasClass(n, "fieldSetValue")) && strings.EqualFold(title, label):
			value = avatureValueText(n)
		}
		return true
	})
	return value
}

// avatureValueText returns a fact's text, its spacing collapsed and the items of a list apart
// (Pomerleau: "Dorval, QC; Montreal, QC").
func avatureValueText(value *html.Node) string {
	var items []string
	walk(value, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "li" {
			items = append(items, textContent(n))
			return false
		}
		return true
	})
	if items == nil {
		items = []string{textContent(value)}
	}
	return distinctJoin(items, "; ", func(item string) string { return strings.Join(strings.Fields(item), " ") })
}
