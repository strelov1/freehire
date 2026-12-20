package aggregators

import (
	"bytes"
	"html"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/flexjson"
	"github.com/strelov1/freehire/internal/platform/json"
)

// ldJobPosting decodes the first schema.org JobPosting block on a posting page into v. It
// mirrors sources.ldJobPosting for the family subpackages, which may import only kit.
func ldJobPosting(root *xhtml.Node, v any) bool {
	var raw json.RawMessage
	walkNode(root, func(n *xhtml.Node) bool {
		if raw != nil {
			return false
		}
		if n.Type == xhtml.ElementNode && n.Data == "script" && nodeAttr(n, "type") == "application/ld+json" {
			if msg, ok := ldJobPostingNode(flexjson.SanitizeControlChars([]byte(nodeText(n)))); ok {
				raw = msg
				return false
			}
		}
		return true
	})
	return raw != nil && json.Unmarshal(raw, v) == nil
}

// scriptByID returns the text of the script element carrying the given id, for server-rendered
// pages that inline their page payload as JSON in a script tag.
func scriptByID(root *xhtml.Node, id string) string {
	var out string
	walkNode(root, func(n *xhtml.Node) bool {
		if out != "" {
			return false
		}
		if n.Type == xhtml.ElementNode && n.Data == "script" && nodeAttr(n, "id") == id {
			out = nodeText(n)
			return false
		}
		return true
	})
	return out
}

func ldJobPostingNode(raw []byte) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false
	}
	if trimmed[0] == '[' {
		var nodes []json.RawMessage
		if json.Unmarshal(trimmed, &nodes) != nil {
			return nil, false
		}
		for _, node := range nodes {
			if isLDJobPosting(node) {
				return node, true
			}
		}
		return nil, false
	}
	if isLDJobPosting(trimmed) {
		return trimmed, true
	}
	var wrapper struct {
		Graph      []json.RawMessage `json:"@graph"`
		MainEntity json.RawMessage   `json:"mainEntity"`
	}
	if json.Unmarshal(trimmed, &wrapper) != nil {
		return nil, false
	}
	for _, node := range wrapper.Graph {
		if isLDJobPosting(node) {
			return node, true
		}
	}
	if isLDJobPosting(wrapper.MainEntity) {
		return wrapper.MainEntity, true
	}
	return nil, false
}

func isLDJobPosting(raw json.RawMessage) bool {
	var probe struct {
		Type string `json:"@type"`
	}
	return json.Unmarshal(raw, &probe) == nil && strings.EqualFold(probe.Type, "JobPosting")
}

func walkNode(n *xhtml.Node, fn func(*xhtml.Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkNode(c, fn)
	}
}

func nodeAttr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *xhtml.Node) string {
	if n.Type == xhtml.TextNode {
		return n.Data
	}
	var b strings.Builder
	var collect func(*xhtml.Node)
	collect = func(x *xhtml.Node) {
		if x.Type == xhtml.TextNode {
			b.WriteString(x.Data)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(n)
	return b.String()
}

func nodeClass(n *xhtml.Node, class string) bool {
	for _, c := range strings.Fields(nodeAttr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func findClassNode(n *xhtml.Node, class string) *xhtml.Node {
	var found *xhtml.Node
	walkNode(n, func(x *xhtml.Node) bool {
		if found != nil {
			return false
		}
		if x.Type == xhtml.ElementNode && nodeClass(x, class) {
			found = x
			return false
		}
		return true
	})
	return found
}

// ldPosting is the common part of a schema.org JobPosting these adapters read. Shapes that a
// board writes as one value or an array (jobLocation, applicantLocationRequirements,
// employmentType) are decoded tolerantly below; baseSalary stays raw so an unusual value shape
// cannot reject the whole posting.
type ldPosting struct {
	Title                         string          `json:"title"`
	Description                   string          `json:"description"`
	DatePosted                    string          `json:"datePosted"`
	ValidThrough                  string          `json:"validThrough"`
	EmploymentType                json.RawMessage `json:"employmentType"`
	JobLocationType               string          `json:"jobLocationType"`
	JobLocation                   ldPlaces        `json:"jobLocation"`
	ApplicantLocationRequirements ldNamedAreas    `json:"applicantLocationRequirements"`
	HiringOrganization            struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	BaseSalary json.RawMessage `json:"baseSalary"`
	Skills     []string        `json:"skills"`
	URL        string          `json:"url"`
}

func ldOneOrMany[T any](raw json.RawMessage) ([]T, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	if raw[0] == '[' {
		var many []T
		if err := json.Unmarshal(raw, &many); err != nil {
			return nil, err
		}
		return many, nil
	}
	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []T{one}, nil
}

type ldPlace struct {
	Address ldAddresses `json:"address"`
}

type ldPlaces []ldPlace

func (p *ldPlaces) UnmarshalJSON(b []byte) error {
	places, err := ldOneOrMany[ldPlace](b)
	if err != nil {
		return err
	}
	*p = places
	return nil
}

type ldAddress struct {
	AddressLocality string          `json:"addressLocality"`
	AddressRegion   string          `json:"addressRegion"`
	AddressCountry  json.RawMessage `json:"addressCountry"`
}

type ldAddresses []ldAddress

func (a *ldAddresses) UnmarshalJSON(b []byte) error {
	addrs, err := ldOneOrMany[ldAddress](b)
	if err != nil {
		return err
	}
	*a = addrs
	return nil
}

// country returns the address country as written: a code ("PT", "CH") or a name ("Portugal").
// Some boards emit it as a schema.org Country object, so both shapes are accepted.
func (a ldAddress) country() string {
	raw := bytes.TrimSpace(a.AddressCountry)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return strings.TrimSpace(s)
		}
	}
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return strings.TrimSpace(obj.Name)
	}
	return ""
}

type ldNamedArea struct {
	Name string `json:"name"`
}

type ldNamedAreas []ldNamedArea

func (a *ldNamedAreas) UnmarshalJSON(b []byte) error {
	areas, err := ldOneOrMany[ldNamedArea](b)
	if err != nil {
		return err
	}
	*a = areas
	return nil
}

func (a ldNamedAreas) names() []string {
	out := make([]string, 0, len(a))
	for _, n := range a {
		if s := strings.TrimSpace(n.Name); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func joinUnique(parts ...string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return strings.Join(out, ", ")
}

// ldLocation renders the place names the posting states and normalizes its countries. A remote
// posting that names applicantLocationRequirements uses those countries alone: the office
// address is not where the work can be done, and the pipeline treats Countries as authoritative.
func ldLocation(places ldPlaces, applicants ldNamedAreas, remote bool) (string, []string) {
	var locs []string
	var addressCountries []string
	seenLoc := map[string]bool{}
	for _, place := range places {
		for _, addr := range place.Address {
			if loc := joinUnique(addr.AddressLocality, addr.AddressRegion); loc != "" && !seenLoc[loc] {
				seenLoc[loc] = true
				locs = append(locs, loc)
			}
			if c := addr.country(); c != "" {
				addressCountries = append(addressCountries, c)
			}
		}
	}
	applicantNames := applicants.names()
	countries := addressCountries
	if remote && len(applicantNames) > 0 {
		countries = applicantNames
	}
	location := strings.Join(locs, "; ")
	if location == "" && len(applicantNames) > 0 {
		location = strings.Join(applicantNames, ", ")
	}
	if location == "" && len(countries) > 0 {
		location = countries[0]
	}
	if location == "" && remote {
		location = "Remote"
	}
	return location, kit.CountriesFromCodes(countries)
}

// ldEmploymentType maps a schema.org employmentType (a string or an array) onto freehire's
// vocabulary, returning the first recognized value.
func ldEmploymentType(raw json.RawMessage) string {
	types, err := ldOneOrMany[string](raw)
	if err != nil {
		return ""
	}
	for _, t := range types {
		switch strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(t)), " ", "_") {
		case "FULL_TIME":
			return "full_time"
		case "PART_TIME":
			return "part_time"
		case "CONTRACTOR", "TEMPORARY":
			return "contract"
		case "INTERN", "INTERNSHIP":
			return "internship"
		}
	}
	return ""
}

func ldRemote(jobLocationType string) bool {
	return strings.EqualFold(strings.TrimSpace(jobLocationType), "TELECOMMUTE")
}

func ldDescription(s string) string {
	return kit.SanitizeHTML(html.UnescapeString(s))
}

func ldPostedAt(s string) *time.Time {
	return kit.ParseRFC3339OrDate(s)
}

// ldDeadline parses validThrough without NotFuture: a deadline is expected to lie in the future.
func ldDeadline(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func applyLDSalary(j *kit.Job, raw json.RawMessage) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var s struct {
		Currency string `json:"currency"`
		Value    struct {
			Value    float64 `json:"value"`
			MinValue float64 `json:"minValue"`
			MaxValue float64 `json:"maxValue"`
			UnitText string  `json:"unitText"`
		} `json:"value"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(s.Currency))
	period := strings.ToLower(strings.TrimSpace(s.Value.UnitText))
	if currency == "" || !kit.IsSalaryPeriod(period) {
		return
	}
	lo := kit.RoundSalaryPart(s.Value.MinValue)
	if lo == nil {
		lo = kit.RoundSalaryPart(s.Value.Value)
	}
	hi := kit.RoundSalaryPart(s.Value.MaxValue)
	if hi == nil {
		hi = kit.RoundSalaryPart(s.Value.Value)
	}
	if lo == nil && hi == nil {
		return
	}
	j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod = lo, hi, currency, period
}
