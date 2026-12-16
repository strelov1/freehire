package atsboard

import "testing"

func TestBoardlessPostingID(t *testing.T) {
	for _, tc := range []struct{ url, source, id string }{
		{"https://www.google.com/about/careers/applications/jobs/results/132507027548054214-software-engineer-iii?location=Zurich", "google", "132507027548054214"},
		{"https://google.com/about/careers/applications/jobs/results/139289021426606790/", "google", "139289021426606790"},
		{"https://WWW.GOOGLE.COM/about/careers/applications/jobs/results/42", "google", "42"},
		// Not a posting: the results listing, a sub-page, a non-numeric id.
		{"https://www.google.com/about/careers/applications/jobs/results/?q=engineer", "", ""},
		{"https://www.google.com/about/careers/applications/jobs/results/123-x/apply", "", ""},
		{"https://www.google.com/about/careers/applications/jobs/results/software-engineer", "", ""},
		// Another host or path, and a URL that does not parse.
		{"https://www.google.com/search?q=jobs", "", ""},
		{"https://boards.greenhouse.io/acme/jobs/123", "", ""},
		{"://bad", "", ""},
	} {
		source, id := BoardlessPostingID(tc.url)
		if source != tc.source || id != tc.id {
			t.Errorf("BoardlessPostingID(%q) = %q, %q; want %q, %q", tc.url, source, id, tc.source, tc.id)
		}
	}
}
