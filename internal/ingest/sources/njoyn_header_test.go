package sources

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// The City of Vaughan's pages carry no JobPosting: the header names the posting and its dates, and
// the page of a removed one has no header.
func TestNjoynDetailReadsAPageWithoutAJobPosting(t *testing.T) {
	page := func(number, posted, closing string) string {
		row := func(label, value string) string {
			return `<div class="row"><span class="tombstonelabel">` + label + `</span> <span class="tombstonevalue">` + value + `</span></div>`
		}
		return `<div id="njnContentContainer">` + row("Job Number:", number) + row("Job Title:", "Recreation Administrative Clerk") +
			row("Date Posted:", posted) + row("Closing Date:", closing) + `<p>Vaughan is one of the fastest-growing cities.</p></div>`
	}
	b, _ := parseNjoynBoard("cityofvaughan/cl4/74035")
	read := func(page string) (Job, error) {
		fake := (&routedHTTP{}).route("Jobid=J0826-0488", page)
		return njoynDetail(context.Background(), fake, CompanyEntry{}, b, njoynRow{id: "J0826-0488", title: "Listed title"})
	}
	j, err := read(page("J0826-0488", "September 9, 2026", "March 9, 2027"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Title != "Recreation Administrative Clerk" || !strings.Contains(j.Description, "fastest-growing cities") ||
		j.PostedAt == nil || j.PostedAt.Format(time.DateOnly) != "2026-09-09" ||
		j.ApplicationDeadline == nil || j.ApplicationDeadline.Format(time.DateOnly) != "2027-03-09" {
		t.Errorf("read %+v, want the header's title and dates and the page's text", j)
	}
	if j, err := read(page("J0826-0488", "N/A", "N/A")); err != nil || j.PostedAt != nil || j.ApplicationDeadline != nil {
		t.Errorf("a posting without dates: %+v, %v", j, err)
	}
	for name, other := range map[string]string{
		"a removed posting": `<div id="njnContentContainer">Sorry, this job is no longer available.</div>`,
		"another posting":   page("J0826-0489", "N/A", "N/A"),
		"no title":          strings.Replace(page("J0826-0488", "N/A", "N/A"), "Recreation Administrative Clerk", "", 1),
	} {
		if j, err := read(other); !errors.Is(err, errNjoynNoPosting) {
			t.Errorf("%s: read as %+v, %v; want the posting deferred", name, j, err)
		}
	}
}
