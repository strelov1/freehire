package linkedinprofile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProfileURL(t *testing.T) {
	ok := map[string]string{
		"https://www.linkedin.com/in/jane-doe-123/":             "https://www.linkedin.com/in/jane-doe-123/",
		"linkedin.com/in/jane-doe-123":                          "https://www.linkedin.com/in/jane-doe-123/",
		"  http://de.linkedin.com/in/jane_doe?trk=public  ":     "https://www.linkedin.com/in/jane_doe/",
		"https://www.linkedin.com/in/jane-doe/details/skills/":  "https://www.linkedin.com/in/jane-doe/",
		"https://www.linkedin.com/in/%D0%B8%D0%B2%D0%B0%D0%BD/": "https://www.linkedin.com/in/%D0%B8%D0%B2%D0%B0%D0%BD/",
	}
	for in, want := range ok {
		got, err := ProfileURL(in)
		if err != nil || got != want {
			t.Errorf("ProfileURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"",
		"jane-doe",
		"https://www.linkedin.com/company/acme/",
		"https://www.linkedin.com/in/",
		"https://linkedin.com.evil.example/in/jane",
		"https://evil.example/?u=linkedin.com/in/jane",
		"https://user@www.linkedin.com/in/jane",
		"https://www.linkedin.com:8443/in/jane",
		"ftp://www.linkedin.com/in/jane",
		"https://www.linkedin.com/in/jane%2F..%2Fx/",
	}
	for _, in := range bad {
		if got, err := ProfileURL(in); !errors.Is(err, ErrBadURL) {
			t.Errorf("ProfileURL(%q) = %q, %v; want ErrBadURL", in, got, err)
		}
	}
}

// page is a public profile in the shape LinkedIn serves a signed-out visitor, cut down.
const page = `<!doctype html><html><head>
<script type="application/ld+json">{"@context":"http://schema.org","@graph":[
 {"@type":"WebPage","name":"Jane Doe"},
 {"@type":"Person","name":"Jane Doe","address":{"@type":"PostalAddress","addressLocality":"Berlin, Germany"},
  "description":"Backend engineer who likes queues."}]}</script>
</head><body><main>
<section class="top-card-layout"><h1>Jane Doe</h1><h2 class="top-card-layout__headline break-words">
  Senior Backend Engineer at Acme</h2>
 <section role="dialog" aria-modal="true"><p>Sign in to view Jane's full profile</p></section></section>
<section class="core-section-container summary" data-section="summary"><h2>About</h2>
 <div><p>Backend engineer who likes queues.</p><button>Show more</button></div></section>
<section data-section="posts"><p>Jane liked a post about cats</p></section>
<section class="experience" data-section="experience"><h2>Experience</h2><ul>
 <li class="experience-item"><h3><span>Senior Backend Engineer</span></h3><h4><a><span>Acme</span></a></h4>
  <p><span class="date-range"><time>Mar 2021</time> - Present <span>3 years</span></span></p>
  <p>Berlin</p><div class="show-more-less-text"><p>Built the billing pipeline in Go and Kafka.</p><button>Show more</button></div></li>
 <li class="experience-item"><h3><span>Engineer</span></h3><h4><span>Initech</span></h4>
  <p><time>2018</time> - <time>2021</time></p></li></ul></section>
<section data-section="educationsDetails"><h2>Education</h2><ul><li><h3>TU Berlin</h3><h4>Computer Science</h4><p>-</p></li></ul></section>
<section data-section="languages"><h2>Languages</h2><ul><li><h3>German</h3><h4>Native</h4></li></ul></section>
<section class="aside-section-container browsemap" data-section="browsemap"><p>John Roe</p></section>
</main></body></html>`

func TestText(t *testing.T) {
	got, err := Text([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := `Jane Doe
Senior Backend Engineer at Acme
Berlin, Germany

About
Backend engineer who likes queues.

Experience
Senior Backend Engineer
Acme
Mar 2021 - Present 3 years
Berlin
Built the billing pipeline in Go and Kafka.
Engineer
Initech
2018 - 2021

Education
TU Berlin
Computer Science

Languages
German
Native`
	if got != want {
		t.Errorf("Text() =\n%s\n\nwant\n%s", got, want)
	}
}

func TestTextAboutFromJSONLD(t *testing.T) {
	p := strings.Replace(page, `data-section="summary"`, `data-section="removed"`, 1)
	got, err := Text([]byte(p))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got, "About\nBackend engineer who likes queues.") {
		t.Errorf("about from JSON-LD missing:\n%s", got)
	}
}

func TestTextNoPerson(t *testing.T) {
	if _, err := Text([]byte(`<html><body><h1>Sign in</h1></body></html>`)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
}

func TestFetch(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		wantErr error
	}{
		{"profile", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(page)) }, nil},
		{"not found", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }, ErrUnavailable},
		{"refused", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(999) }, ErrUnavailable},
		{"renamed handle", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/in/jane-doe-2/" {
				http.Redirect(w, r, "/in/jane-doe-2/", http.StatusMovedPermanently)
				return
			}
			_, _ = w.Write([]byte(page))
		}, nil},
		{"redirect off profiles", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/in/jane", http.StatusFound)
		}, ErrUnavailable},
		{"redirect loop", func(w http.ResponseWriter, r *http.Request) {
			next := "/in/a-1/"
			if r.URL.Path == next {
				next = "/in/a-2/"
			}
			http.Redirect(w, r, next, http.StatusFound)
		}, ErrUnavailable},
		{"page at the limit", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(page + strings.Repeat(" ", maxPageBytes-len(page))))
		}, nil},
		{"page over the limit", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(page + strings.Repeat(" ", maxPageBytes+1-len(page))))
		}, errTooLarge},
		{"auth wall", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/authwall" {
				http.Redirect(w, r, "/authwall?trk=x", http.StatusFound)
				return
			}
			_, _ = w.Write([]byte(`<html><body>Join LinkedIn</body></html>`))
		}, ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			target, _ := url.Parse(srv.URL)
			// Every request goes to the test server whatever its host, as through the fetch tier.
			client := &http.Client{
				Transport:     rewriteHost{target: target},
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			text, err := NewFetcher(client).Fetch(context.Background(), "https://www.linkedin.com/in/jane-doe/")
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			// The address read last (a renamed handle's new one) sits under the name.
			if err != nil || !strings.HasPrefix(text, "Jane Doe\nhttps://www.linkedin.com/in/jane-doe") {
				t.Fatalf("Fetch() = %q, %v", text, err)
			}
		})
	}
}

type rewriteHost struct{ target *url.URL }

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.URL.Scheme, out.URL.Host = r.target.Scheme, r.target.Host
	return http.DefaultTransport.RoundTrip(out)
}
