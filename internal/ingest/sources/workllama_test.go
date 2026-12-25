package sources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// workllamaFake serves the POST listing pages and the GET detail the adapter calls.
type workllamaFake struct {
	pages     map[int][]workllamaPosting // resultPage -> the postings that page answers
	errCode   string                     // when set, every page answers errorCode=<code>, no jobs
	listErr   bool                       // the listing POST fails
	details   map[int64]workllamaPosting
	detailOK  map[int64]bool // ids that answer a posting (false/absent = none found)
	detailErr map[int64]bool
	listCode  string
	firstPage string
}

func (f *workllamaFake) PostJSON(_ context.Context, url string, body, v any) error {
	if f.listErr {
		return errors.New("list boom")
	}
	req, ok := body.(workllamaListRequest)
	if !ok {
		return fmt.Errorf("workllamaFake: unexpected body %T", body)
	}
	if f.listCode != "" {
		if url != "https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting" {
			return fmt.Errorf("workllamaFake: unexpected listing URL %q", url)
		}
		actual, err := json.Marshal(req)
		if err != nil {
			return err
		}
		want := fmt.Sprintf(`{"filter":{"companyCode":%q},"resultSize":100,"resultPage":%d,"keywords":""}`,
			f.listCode, req.ResultPage)
		if string(actual) != want {
			return fmt.Errorf("workllamaFake: listing body = %s, want %s", actual, want)
		}
	}
	if req.ResultPage == 1 && f.firstPage != "" {
		return json.Unmarshal([]byte(f.firstPage), v)
	}
	resp := workllamaListResponse{}
	if f.errCode != "" {
		code := f.errCode
		resp.ErrorCode = &code
	} else {
		resp.PublishedJobs = f.pages[req.ResultPage]
	}
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (f *workllamaFake) GetJSON(_ context.Context, url string, v any) error {
	if !strings.Contains(url, "/job-posting/") {
		return fmt.Errorf("workllamaFake: unexpected URL %q", url)
	}
	var id int64
	var code string
	if _, err := fmt.Sscanf(url, "https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting/%d?companyCode=%s", &id, &code); err != nil {
		return fmt.Errorf("workllamaFake: bad detail URL %q: %w", url, err)
	}
	if f.detailErr[id] {
		return errors.New("detail boom")
	}
	if !f.detailOK[id] {
		b, _ := json.Marshal(struct {
			PublishedJobs []workllamaPosting `json:"publishedJobs"`
		}{})
		return json.Unmarshal(b, v)
	}
	b, err := json.Marshal(struct {
		PublishedJobs []workllamaPosting `json:"publishedJobs"`
	}{PublishedJobs: []workllamaPosting{f.details[id]}})
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// workllamaRow builds a listing row naming the given fields.
func workllamaRow(id int64, name string) workllamaPosting {
	return workllamaPosting{
		JobPostingID: id,
		PostingName:  name,
		CompanyName:  "MatrixCare",
		CompanyCode:  "MATRIXCARE",
		IsRemote:     true,
		PublishDTTM:  1796393081000,
		PayLow:       220000,
		PayHigh:      240000,
		PayUOMText:   "Year",
		Currency:     "USD",
		TypeText:     "Full Time",
		Facility:     workllamaFacility{City: "Remote", State: "US", Country: "US"},
		Description:  "<p>About MatrixCare</p>",
	}
}

func TestWorkllamaFetchMapsListing(t *testing.T) {
	fake := &workllamaFake{
		listCode: "MATRIXCARE",
		firstPage: `{"publishedJobs":[{
			"jobPostingId":7297834,
			"jobPostingName":"VP Quality Engineering",
			"companyName":"MatrixCare",
			"companyCode":"MATRIXCARE",
			"isRemote":true,
			"jobPublishDTTM":1796393081000,
			"jobPayRateLow":220000,
			"jobPayRateHigh":240000,
			"jobPayUOMText":"Year",
			"jobCurrencyCode":"USD",
			"jobPostingTypeText":"Full Time",
			"facility":{"city":"Remote","state":"US","country":"US"},
			"jobPostingDescription":"<p>About MatrixCare</p><script>alert(1)</script>"
		}]}`,
	}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "7297834" {
		t.Errorf("ExternalID = %q", j.ExternalID)
	}
	wantURL := "https://matrixcare.workllama.com/atsuser/jobdetails/7297834"
	if j.URL != wantURL {
		t.Errorf("URL = %q, want %q", j.URL, wantURL)
	}
	if j.Title != "VP Quality Engineering" || j.Company != "MatrixCare" {
		t.Errorf("title/company = %q/%q", j.Title, j.Company)
	}
	if j.Description == "" || strings.Contains(j.Description, "<script>") {
		t.Errorf("Description = %q, want sanitized HTML", j.Description)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "us" {
		t.Errorf("Countries = %v, want [us]", j.Countries)
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Month() != time.December || j.PostedAt.UTC().Year() != 2026 {
		t.Errorf("PostedAt = %v, want 2026-12-03", j.PostedAt)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 220000 || j.SalaryMax == nil || *j.SalaryMax != 240000 {
		t.Errorf("salary = %v-%v, want 220000-240000", j.SalaryMin, j.SalaryMax)
	}
	if j.SalaryCurrency != "USD" || j.SalaryPeriod != "year" {
		t.Errorf("currency/period = %q/%q, want USD/year", j.SalaryCurrency, j.SalaryPeriod)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("EmploymentType = %q, want full_time", j.EmploymentType)
	}
	if j.WorkMode != "remote" {
		t.Errorf("WorkMode = %q, want remote", j.WorkMode)
	}
	if string(j.ApplyMethod) != "onsite" || j.ExternalApplyURL != "" {
		t.Errorf("apply = %q/%q, want onsite/empty", j.ApplyMethod, j.ExternalApplyURL)
	}
}

func TestWorkllamaLocationJoinsCityState(t *testing.T) {
	fake := &workllamaFake{pages: map[int][]workllamaPosting{1: {
		workllamaPosting{JobPostingID: 1, PostingName: "A", CompanyName: "C",
			Facility: workllamaFacility{City: "Bangalore", State: "KA", Country: "IN"}},
	}}}
	jobs, _ := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "acme"})
	if len(jobs) != 1 || jobs[0].Location != "Bangalore, KA" {
		t.Errorf("Location = %v, want %q", jobs, "Bangalore, KA")
	}
}

func TestWorkllamaErrorCodeAnswersAnEmptyBoard(t *testing.T) {
	fake := &workllamaFake{errCode: "1111"}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch with errorCode: %v", err)
	}
	if len(jobs) != 0 {
		t.Errorf("Fetch with errorCode = %d jobs, want 0", len(jobs))
	}
	fake = &workllamaFake{pages: map[int][]workllamaPosting{1: {}}}
	jobs, err = NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch with empty page: %v", err)
	}
	if len(jobs) != 0 {
		t.Errorf("Fetch with empty page = %d jobs, want 0", len(jobs))
	}
}

func TestWorkllamaRowWithoutIDOrTitleIsExcluded(t *testing.T) {
	fake := &workllamaFake{pages: map[int][]workllamaPosting{1: {
		workllamaPosting{PostingName: "no id"},
		workllamaPosting{JobPostingID: 5},
		workllamaRow(6, "kept"),
	}}}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "6" {
		t.Errorf("jobs = %v, want only id 6", jobs)
	}
}

func TestWorkllamaPaginationWalksToTheShortPage(t *testing.T) {
	full := make([]workllamaPosting, workllamaPageSize)
	for i := range full {
		full[i] = workllamaRow(int64(1000+i), fmt.Sprintf("Job %d", i))
	}
	fake := &workllamaFake{pages: map[int][]workllamaPosting{
		1: full,
		2: {workllamaRow(2000, "Last")},
	}}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != workllamaPageSize+1 {
		t.Errorf("Fetch = %d jobs, want %d", len(jobs), workllamaPageSize+1)
	}
	if jobs[len(jobs)-1].ExternalID != "2000" {
		t.Errorf("last ExternalID = %q, want 2000", jobs[len(jobs)-1].ExternalID)
	}
}

func TestWorkllamaListingFailureFailsTheCrawl(t *testing.T) {
	fake := &workllamaFake{listErr: true}
	if _, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"}); err == nil {
		t.Errorf("Fetch with a failing listing = nil error, want failure")
	}
}

func TestWorkllamaUnmappedPicklistsLeaveFieldsUnset(t *testing.T) {
	row := workllamaRow(10, "Odd")
	row.TypeText = "Apprenticeship"
	row.TypeCode = "99"
	row.PlacementText = "Direct Hire"
	row.PayUOMText = "Fortnight"
	row.IsRemote = false
	fake := &workllamaFake{pages: map[int][]workllamaPosting{1: {row}}}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	j := jobs[0]
	if j.EmploymentType != "" || j.Engagement != nil || j.SalaryPeriod != "" || j.WorkMode != "" {
		t.Errorf("facets = %q/%v/%q/%q, want all unset", j.EmploymentType, j.Engagement, j.SalaryPeriod, j.WorkMode)
	}
}

func TestWorkllamaEngagementAndPartTimeMap(t *testing.T) {
	row := workllamaRow(11, "Contractor")
	row.TypeText = "Part Time - Seasonal"
	row.PlacementText = "Contract To Hire"
	row.PayUOMText = "Day"
	fake := &workllamaFake{pages: map[int][]workllamaPosting{1: {row}}}
	jobs, _ := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
	j := jobs[0]
	if j.EmploymentType != "part_time" {
		t.Errorf("EmploymentType = %q, want part_time", j.EmploymentType)
	}
	if len(j.Engagement) != 1 || j.Engagement[0] != "contract_to_hire" {
		t.Errorf("Engagement = %v, want [contract_to_hire]", j.Engagement)
	}
	if j.SalaryPeriod != "day" {
		t.Errorf("SalaryPeriod = %q, want day", j.SalaryPeriod)
	}
}

func TestWorkllamaDetailReadsOnePosting(t *testing.T) {
	fake := &workllamaFake{
		details:  map[int64]workllamaPosting{7297834: workllamaRow(7297834, "VP Quality Engineering")},
		detailOK: map[int64]bool{7297834: true},
	}
	s := NewWorkllama(fake).(interface {
		detail(ctx context.Context, board string, id int64) (workllamaPosting, bool, error)
	})
	p, found, err := s.detail(context.Background(), "matrixcare", 7297834)
	if err != nil || !found || p.PostingName != "VP Quality Engineering" {
		t.Errorf("detail = %v/%v/%v, want the posting", p, found, err)
	}
	_, found, err = s.detail(context.Background(), "matrixcare", 1)
	if err != nil || found {
		t.Errorf("unknown detail = found %v err %v, want not found, nil", found, err)
	}
}

// The AgileOne | Merck tenant: the portal's subdomain (agileonepharma) is not the company code
// (MERCK), so the board spells both. Row values are the live ones of 2026-12-23.
func TestWorkllamaBoardNamesSubdomainAndCompanyCode(t *testing.T) {
	fake := &workllamaFake{
		listCode: "MERCK",
		firstPage: `{"publishedJobs":[{
			"jobPostingId":7317342,
			"jobPostingName":"Scientist, FAIR Data Platform",
			"jobPostingType":"01",
			"companyName":"AgileOne | Merck",
			"companyCode":"MERCK",
			"jobPayRateLow":48.0,
			"jobPayRateHigh":72.0,
			"jobPayUOMText":"Hour",
			"jobCurrencyCode":"USD",
			"candidatePlacementTypeText":"Temporary Assignment",
			"facility":{"city":"Cambridge","state":"MA","country":"US"}
		}]}`,
	}
	jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "agileonepharma/merck"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	j := jobs[0]
	if want := "https://agileonepharma.workllama.com/atsuser/jobdetails/7317342"; j.URL != want {
		t.Errorf("URL = %q, want %q", j.URL, want)
	}
	if j.Company != "AgileOne | Merck" {
		t.Errorf("Company = %q", j.Company)
	}
	// The type picklist says "01" (Full Time) on every row; the placement says it is temporary.
	if j.EmploymentType != "contract" {
		t.Errorf("EmploymentType = %q, want contract", j.EmploymentType)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 48 || j.SalaryMax == nil || *j.SalaryMax != 72 ||
		j.SalaryCurrency != "USD" || j.SalaryPeriod != "hour" {
		t.Errorf("salary = %v-%v %s/%s, want 48-72 USD/hour", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
}

func TestWorkllamaMalformedBoardFails(t *testing.T) {
	for _, board := range []string{
		"", "/merck", "agileonepharma/", "a/b/c", "agileonepharma.workllama.com/merck", "https://merck",
		"-/merck", "-agileone/merck", "agileone-/merck", strings.Repeat("a", 64) + "/merck",
		"agileonepharma/-merck", "agileonepharma/merck-", "agileonepharma/" + strings.Repeat("a", 64),
	} {
		if err := (workllama{}).ValidateBoard(board); err == nil {
			t.Errorf("ValidateBoard(%q) = nil, want error", board)
		}
		if _, err := NewWorkllama(&workllamaFake{}).Fetch(context.Background(), CompanyEntry{Board: board}); err == nil {
			t.Errorf("Fetch(%q) = nil error, want failure", board)
		}
	}
	for _, board := range []string{"matrixcare", "agileonepharma/merck", "agile-one/merck", strings.Repeat("a", 63) + "/m"} {
		if err := (workllama{}).ValidateBoard(board); err != nil {
			t.Errorf("ValidateBoard(%q) = %v, want nil", board, err)
		}
	}
}

// The company code alone selects the postings, so every subdomain before it is the same board.
func TestWorkllamaBoardsShareAnIdentityByCompanyCode(t *testing.T) {
	key := func(board string) string {
		k, _ := BoardDedupeKey(CompanyEntry{Provider: "workllama", Board: board})
		return k
	}
	want := key("agileonepharma/merck")
	for _, board := range []string{"merck", "MERCK", "pharmatempjobs/merck"} {
		if got := key(board); got != want {
			t.Errorf("BoardDedupeKey(%q) = %q, want %q", board, got, want)
		}
	}
	if key("matrixcare") == want {
		t.Error("two tenants share a board identity")
	}
}

func TestWorkllamaPesoPayOutsideColombiaIsDropped(t *testing.T) {
	for country, wantPay := range map[string]bool{"US": false, "": false, "CO": true} {
		row := workllamaRow(12, "Scientist - II")
		row.Currency = "COP"
		row.Facility.Country = country
		fake := &workllamaFake{pages: map[int][]workllamaPosting{1: {row}}}
		jobs, err := NewWorkllama(fake).Fetch(context.Background(), CompanyEntry{Board: "matrixcare"})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		j := jobs[0]
		if !wantPay {
			if j.SalaryMin != nil || j.SalaryMax != nil || j.SalaryCurrency != "" || j.SalaryPeriod != "" {
				t.Errorf("country %q: pay = %v-%v %s/%s, want none", country, j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
			}
			continue
		}
		if j.SalaryMin == nil || *j.SalaryMin != 220000 || j.SalaryMax == nil || *j.SalaryMax != 240000 ||
			j.SalaryCurrency != "COP" || j.SalaryPeriod != "year" {
			t.Errorf("country %q: pay = %v-%v %s/%s, want 220000-240000 COP/year", country, j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
		}
	}
}

// The platform's firewall refuses a User-Agent holding a link or "bot".
func TestWorkllamaRegistryUserAgentHasNoLink(t *testing.T) {
	src, ok := All(NewClient())["workllama"].(workllama)
	if !ok {
		t.Fatal("workllama is not registered")
	}
	client, ok := src.http.(*Client)
	if !ok {
		t.Fatalf("transport = %T, want *Client", src.http)
	}
	ua := strings.ToLower(client.userAgent)
	if !strings.Contains(ua, "freehire") || strings.Contains(ua, "://") || strings.Contains(ua, "bot") {
		t.Errorf("User-Agent = %q, want one naming the project without a link or \"bot\"", client.userAgent)
	}
}
