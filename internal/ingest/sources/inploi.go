package sources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

const (
	inploiHost      = "www.inploi.com"
	inploiAPI       = "https://api.inploi.com/search/results"
	inploiPageSize  = 100
	inploiMaxTotal  = 50000
	inploiMaxNew    = 400
	inploiKeyHeader = "x-publishable-key"
)

var (
	inploiBoard = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)
	inploiKey   = regexp.MustCompile(`\bpk_[A-Za-z0-9_-]{12,}\b`)
)

type inploiHTTP interface {
	HTMLResolvedGetter
	HTMLGetter
	HeaderJSONGetter
}

type inploi struct {
	http     inploiHTTP
	pageSize int
	maxNew   int
	pick     func(int) int
}

func NewInploi(c inploiHTTP) Source {
	return inploi{http: c, pageSize: inploiPageSize, maxNew: inploiMaxNew}
}

func (inploi) Provider() string { return "inploi" }

func (inploi) FullBoardListing() {}

func (s inploi) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s inploi) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := s.list(ctx, e)
	if err != nil {
		return nil, err
	}
	var fresh []inploiPosting
	var refresh []Job
	for _, p := range postings {
		if seen(p.ID) {
			refresh = append(refresh, Job{
				ExternalID:  p.ID,
				URL:         p.URL,
				Title:       p.Title,
				Company:     p.Company,
				SeenRefresh: true,
			})
			continue
		}
		fresh = append(fresh, p)
	}
	if len(fresh) > s.maxNew {
		// Keep half the budget on the head and sample the rest independently of the
		// clock: hourly rotation can skip the same backlog on a two-hour cadence.
		head := s.maxNew / 2
		rest := fresh[head:]
		pick := s.pick
		if pick == nil {
			pick = rand.IntN
		}
		start := pick(len(rest))
		picked := append([]inploiPosting(nil), fresh[:head]...)
		for i := range s.maxNew - head {
			picked = append(picked, rest[(start+i)%len(rest)])
		}
		fresh = picked
	}
	return append(fetchDetails(fresh, defaultDetailWorkers, func(p inploiPosting) (Job, bool) {
		return s.detail(ctx, p)
	}), refresh...), nil
}

func (s inploi) list(ctx context.Context, e CompanyEntry) ([]inploiPosting, error) {
	board := strings.ToLower(strings.TrimSpace(e.Board))
	if !inploiBoard.MatchString(board) {
		return nil, fmt.Errorf("inploi: board %q is not a company slug", e.Board)
	}
	key, filters, host, err := s.creds(ctx, board)
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	var postings []inploiPosting
	var total, last int
	for page := 1; ; page++ {
		if page > (inploiMaxTotal+s.pageSize-1)/s.pageSize {
			return nil, fmt.Errorf("inploi: board %s: page %d is past the listing cap", board, page)
		}
		body, err := s.page(ctx, board, key, filters, page)
		if err != nil {
			return nil, err
		}
		rows, pageTotal, pageLast, err := inploiPageRows(body, page, s.pageSize)
		if err != nil {
			return nil, fmt.Errorf("inploi: board %s: %w", board, err)
		}
		if page == 1 {
			total, last = pageTotal, pageLast
			if total > inploiMaxTotal {
				return nil, fmt.Errorf("inploi: board %s: source lists %d postings, past %d", board, total, inploiMaxTotal)
			}
		} else if pageTotal != total || pageLast != last {
			return nil, fmt.Errorf("inploi: board %s: pagination changed during the walk", board)
		}
		for _, item := range rows {
			p, err := inploiPostingFrom(e.Company, host, item)
			if err != nil {
				return nil, fmt.Errorf("inploi: board %s: %w", board, err)
			}
			if _, ok := seen[p.ID]; ok {
				continue
			}
			seen[p.ID] = struct{}{}
			postings = append(postings, p)
		}
		if page >= last {
			break
		}
	}
	if len(postings) != total {
		return nil, fmt.Errorf("inploi: board %s: read %d postings, source listed %d", board, len(postings), total)
	}
	return postings, nil
}

// inploiFilters is the filter a career site's own search applies before a visitor picks one, by
// field name ({"segment_ids": ["248"]}).
type inploiFilters map[string][]string

func (s inploi) creds(ctx context.Context, board string) (key string, filters inploiFilters, host string, err error) {
	root, final, err := s.http.GetHTMLResolved(ctx, inploiSearchURL(board))
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone) {
			return "", nil, "", fmt.Errorf("inploi: board %q: %w", board, ErrBoardGone)
		}
		return "", nil, "", fmt.Errorf("inploi: board %s: %w", board, err)
	}
	host, err = inploiCareerHost(final)
	if err != nil {
		return "", nil, "", fmt.Errorf("inploi: board %s: %w", board, err)
	}
	key, filters = inploiCreds(inploiNodeText(root))
	if key != "" {
		return key, filters, host, nil
	}
	if path, err := url.Parse(final); err == nil && !inploiSearchPath(path.Path) {
		root, err = s.http.GetHTML(ctx, "https://"+host+"/search")
		if err != nil {
			return "", nil, "", fmt.Errorf("inploi: board %s: %w", board, err)
		}
		key, filters = inploiCreds(inploiNodeText(root))
	}
	if key == "" {
		return "", nil, "", fmt.Errorf("inploi: board %s: search page did not name its key and default filter", board)
	}
	return key, filters, host, nil
}

func inploiSearchURL(board string) string {
	return "https://" + inploiHost + "/company/" + url.PathEscape(board) + "/search"
}

func inploiSearchPath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return strings.HasSuffix(path, "/search")
}

func inploiCareerHost(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", fmt.Errorf("career page %q is not an https host", raw)
	}
	return u.Hostname(), nil
}

// React Router serializes search configuration as a flat table: object keys and
// values reference other cells. Resolve the schema before choosing credentials;
// adjacent strings or a filter's options are not evidence of what the page searches by.
// key is empty unless the page names both its key and its search's default filter.
func inploiCreds(text string) (key string, filters inploiFilters) {
	const prefix = "window.__reactRouterContext.streamController.enqueue("
	for _, chunk := range strings.Split(text, prefix)[1:] {
		var encoded string
		if json.NewDecoder(strings.NewReader(chunk)).Decode(&encoded) != nil {
			continue
		}
		var table []any
		if json.Unmarshal([]byte(encoded), &table) != nil || len(table) == 0 {
			continue
		}
		var resolve func(any, map[int]bool, int) any
		resolve = func(value any, visiting map[int]bool, depth int) any {
			if depth > 100 {
				return nil
			}
			if n, ok := value.(float64); ok {
				i := int(n)
				if float64(i) != n || i < 0 || i >= len(table) || visiting[i] {
					return nil
				}
				// Numbers stored in cells are literal values, not another reference.
				if _, literal := table[i].(float64); literal {
					return table[i]
				}
				visiting[i] = true
				result := resolve(table[i], visiting, depth+1)
				delete(visiting, i)
				return result
			}
			switch v := value.(type) {
			case map[string]any:
				result := make(map[string]any, len(v))
				for name, child := range v {
					if !strings.HasPrefix(name, "_") {
						return nil
					}
					i, err := strconv.Atoi(name[1:])
					if err != nil || i < 0 || i >= len(table) {
						return nil
					}
					field, ok := table[i].(string)
					if !ok {
						return nil
					}
					result[field] = resolve(child, visiting, depth+1)
				}
				return result
			case []any:
				result := make([]any, len(v))
				for i, child := range v {
					result[i] = resolve(child, visiting, depth+1)
				}
				return result
			default:
				return value
			}
		}
		root, _ := resolve(table[0], map[int]bool{}, 0).(map[string]any)
		loaders, _ := root["loaderData"].(map[string]any)
		for _, loader := range loaders {
			route, _ := loader.(map[string]any)
			page, _ := route["page"].(map[string]any)
			sdk, _ := page["sdk"].(map[string]any)
			pageKey, _ := sdk["apiKey"].(string)
			if pageKey == "" || inploiKey.FindString(pageKey) != pageKey {
				continue
			}
			pageFilters, ok := inploiDefaultFilters(page["sections"])
			if !ok {
				continue
			}
			if key != "" && (key != pageKey || !maps.EqualFunc(filters, pageFilters, slices.Equal)) {
				return "", nil
			}
			key, filters = pageKey, pageFilters
		}
	}
	return key, filters
}

// inploiDefaultFilters finds the filter the page's search starts with ("defaultFilters", a list
// of values per field) anywhere under its sections. ok is false when no search names one, when
// two disagree, or when one is empty or not lists of text.
func inploiDefaultFilters(sections any) (found inploiFilters, ok bool) {
	valid := true
	var visit func(any)
	visit = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			if raw := v["defaultFilters"]; raw != nil {
				f, readable := inploiReadFilters(raw)
				if !readable || (ok && !maps.EqualFunc(found, f, slices.Equal)) {
					valid = false
				}
				found, ok = f, true
			}
			for _, child := range v {
				visit(child)
			}
		case []any:
			for _, child := range v {
				visit(child)
			}
		}
	}
	visit(sections)
	return found, ok && valid
}

func inploiReadFilters(raw any) (inploiFilters, bool) {
	fields, ok := raw.(map[string]any)
	if !ok || len(fields) == 0 {
		return nil, false
	}
	out := make(inploiFilters, len(fields))
	for name, value := range fields {
		list, ok := value.([]any)
		if !ok || len(list) == 0 {
			return nil, false
		}
		for _, item := range list {
			text, ok := item.(string)
			if !ok || text == "" {
				return nil, false
			}
			out[name] = append(out[name], text)
		}
	}
	return out, true
}

func inploiNodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func (s inploi) page(ctx context.Context, board, key string, filters inploiFilters, page int) (inploiEnvelope, error) {
	query := url.Values{"query": {""}, "page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(s.pageSize)}}
	for name, values := range filters {
		for i, value := range values {
			query.Set(fmt.Sprintf("filters[%s][%d]", name, i), value)
		}
	}
	u := inploiAPI + "?" + query.Encode()
	var body inploiEnvelope
	err := s.http.GetJSONWithHeaders(ctx, u, map[string]string{inploiKeyHeader: key}, &body)
	if err != nil {
		return inploiEnvelope{}, fmt.Errorf("inploi: board %s: %w", board, err)
	}
	return body, nil
}

func inploiPageRows(body inploiEnvelope, page, pageSize int) ([]inploiItem, int, int, error) {
	if len(body.Data) == 0 || bytes.Equal(bytes.TrimSpace(body.Data), []byte("null")) {
		return nil, 0, 0, fmt.Errorf("the listing response carries no %q collection", "data")
	}
	if body.Pagination == nil {
		return nil, 0, 0, fmt.Errorf("the listing response carries no pagination")
	}
	var rows []inploiItem
	if err := json.Unmarshal(body.Data, &rows); err != nil {
		return nil, 0, 0, fmt.Errorf("the listing response is not a job list")
	}
	p := body.Pagination
	if p.Total < 0 || p.CurrentPage != page || p.LastPage < 1 {
		return nil, 0, 0, fmt.Errorf("the listing response has invalid pagination")
	}
	expectedLast := max(1, (p.Total+pageSize-1)/pageSize)
	expectedRows := min(pageSize, max(p.Total-(page-1)*pageSize, 0))
	if p.LastPage != expectedLast || len(rows) != expectedRows {
		return nil, 0, 0, fmt.Errorf("read %d rows on page %d, source listed %d of %d", len(rows), page, expectedRows, p.Total)
	}
	return rows, p.Total, p.LastPage, nil
}

func inploiPostingFrom(company, host string, item inploiItem) (inploiPosting, error) {
	id := strings.TrimSpace(item.ID.String())
	title := strings.TrimSpace(item.Title)
	if id == "" || title == "" || id == "0" {
		return inploiPosting{}, fmt.Errorf("posting %q has no id or title", item.ID.String())
	}
	name := strings.TrimSpace(item.CompanyName)
	if name == "" {
		name = company
	}
	p := inploiPosting{
		ID:             id,
		URL:            "https://" + host + "/job/" + url.PathEscape(id),
		Title:          title,
		Company:        name,
		Location:       joinNonEmpty(item.Town, item.City, item.Country),
		EmploymentType: inploiEmployment(item.EmploymentType, item.ContractType),
		WorkMode:       inploiWorkMode(item.LocationType),
		PostedAt:       parseRFC3339(item.CreatedAt),
	}
	if code := location.NormalizeCountry(item.Country); code != "" {
		p.Country = code
	}
	p.SalaryMin, p.SalaryMax, p.SalaryCurrency, p.SalaryPeriod = inploiSalary(item)
	return p, nil
}

func inploiEmployment(kind, contract string) string {
	if et := schemaEmploymentType(kind); et != "" {
		return et
	}
	return schemaEmploymentType(contract)
}

func inploiWorkMode(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "remote", "fully_remote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "onsite", "on-site", "office":
		return "onsite"
	default:
		return ""
	}
}

func inploiSalary(item inploiItem) (min, max *int, currency, period string) {
	if item.masked() {
		return nil, nil, "", ""
	}
	period = inploiPayPeriod[strings.ToUpper(strings.TrimSpace(item.PayType))]
	currency = strings.ToUpper(strings.TrimSpace(item.PayCurrency))
	if currency == "" {
		currency = strings.ToUpper(strings.TrimSpace(item.CurrencyCode))
	}
	if period == "" || len(currency) != 3 {
		return nil, nil, "", ""
	}
	lo, hi := roundSalaryPart(float64(item.PayMin)), roundSalaryPart(float64(item.PayMax))
	if lo == nil && hi == nil {
		lo = roundSalaryPart(float64(item.Pay))
		hi = lo
	}
	if lo == nil && hi == nil {
		return nil, nil, "", ""
	}
	return lo, hi, currency, period
}

var inploiPayPeriod = map[string]string{
	"ANNUALLY": "year",
	"MONTHLY":  "month",
	"DAILY":    "day",
	"HOURLY":   "hour",
}

func (s inploi) detail(ctx context.Context, p inploiPosting) (Job, bool) {
	root, err := s.http.GetHTML(ctx, p.URL)
	if err != nil {
		if detailUnreadable(err) {
			return unreadableDetail(p.ID, p.URL, p.Company), true
		}
		return Job{}, false
	}
	var posting struct {
		Description string `json:"description"`
	}
	if !ldJobPosting(root, &posting) || strings.TrimSpace(posting.Description) == "" {
		return unreadableDetail(p.ID, p.URL, p.Company), true
	}
	body := strings.TrimSpace(posting.Description)
	if !strings.Contains(body, "<") {
		body = plainTextToHTML(body)
	}
	job := Job{
		ExternalID:     p.ID,
		URL:            p.URL,
		Title:          p.Title,
		Company:        p.Company,
		Location:       p.Location,
		Description:    sanitizeHTML(body),
		WorkMode:       p.WorkMode,
		EmploymentType: p.EmploymentType,
		PostedAt:       p.PostedAt,
		SalaryMin:      p.SalaryMin,
		SalaryMax:      p.SalaryMax,
		SalaryCurrency: p.SalaryCurrency,
		SalaryPeriod:   p.SalaryPeriod,
	}
	if p.Country != "" {
		job.Countries = []string{p.Country}
	}
	return job, true
}

type inploiPosting struct {
	ID             string
	URL            string
	Title          string
	Company        string
	Location       string
	EmploymentType string
	WorkMode       string
	PostedAt       *time.Time
	Country        string
	SalaryMin      *int
	SalaryMax      *int
	SalaryCurrency string
	SalaryPeriod   string
}

type inploiEnvelope struct {
	Data       json.RawMessage `json:"data"`
	Pagination *struct {
		Total       int `json:"total"`
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
	} `json:"pagination"`
}

type inploiItem struct {
	ID             inploiID     `json:"id"`
	Title          string       `json:"title"`
	CompanyName    string       `json:"company_name"`
	EmploymentType string       `json:"employment_type"`
	ContractType   string       `json:"contract_type"`
	LocationType   string       `json:"location_type"`
	Town           string       `json:"town"`
	City           string       `json:"city"`
	Country        string       `json:"country"`
	CreatedAt      string       `json:"created_at"`
	Pay            inploiAmount `json:"pay"`
	PayMin         inploiAmount `json:"pay_min"`
	PayMax         inploiAmount `json:"pay_max"`
	PayType        string       `json:"pay_type"`
	PayCurrency    string       `json:"pay_currency"`
	CurrencyCode   string       `json:"currency_code"`
	PayDisplay     *bool        `json:"pay_display"`
	PayMask        *bool        `json:"pay_mask"`
}

func (item inploiItem) masked() bool {
	if item.PayMask != nil && *item.PayMask {
		return true
	}
	return item.PayDisplay != nil && !*item.PayDisplay
}

type inploiID string

func (id inploiID) String() string { return string(id) }

func (id *inploiID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*id = inploiID(s)
		return nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return err
	}
	*id = inploiID(strconv.FormatInt(n, 10))
	return nil
}

type inploiAmount float64

func (a *inploiAmount) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
		if s == "" {
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*a = inploiAmount(f)
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return err
	}
	*a = inploiAmount(f)
	return nil
}
