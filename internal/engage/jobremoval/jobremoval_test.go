package jobremoval

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseJobRef(t *testing.T) {
	const slug = "senior-go-engineer-acme-bwbio6jg"
	for _, in := range []string{
		slug,
		"  " + slug + "\n",
		"https://freehire.me/jobs/" + slug,
		"https://freehire.me/jobs/" + slug + "/",
		"https://freehire.me/jobs/" + slug + "/copies?ref=x#top",
		"http://www.freehire.me/jobs/" + slug,
		"freehire.me/jobs/" + slug,
		"freehire.me/jobs/" + slug + "?ref=x",
		"freehire.me/jobs/" + slug + "#apply",
		"/jobs/" + slug,
		"https://freehire.me/jobs/SENIOR-GO-ENGINEER-ACME-BWBIO6JG",
	} {
		if got, ok := ParseJobRef(in); !ok || got != slug {
			t.Errorf("ParseJobRef(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{
		"", "short", "https://freehire.me/companies/acme", "https://freehire.me/", "../../etc/passwd",
		"https://freehire.me/jobs/", "bad slug with spaces", "drop;table",
	} {
		if got, ok := ParseJobRef(in); ok {
			t.Errorf("ParseJobRef(%q) = %q, want refused", in, got)
		}
	}
}

func TestCloudflarePurgeByPrefix(t *testing.T) {
	var path, auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"success":true,"errors":[]}`))
	}))
	defer srv.Close()
	p := &cloudflarePurger{zoneID: "z1", token: "tok", host: "freehire.me", base: srv.URL, http: &http.Client{Timeout: time.Second}}
	if err := p.PurgeJob(context.Background(), "a-job-bwbio6jg"); err != nil {
		t.Fatal(err)
	}
	if path != "/zones/z1/purge_cache" || auth != "Bearer tok" || body != `{"prefixes":["freehire.me/jobs/a-job-bwbio6jg"]}` {
		t.Fatalf("path %q auth %q body %s", path, auth, body)
	}
}

func TestCloudflarePurgeReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"message":"no"}]}`))
	}))
	defer srv.Close()
	p := &cloudflarePurger{zoneID: "z1", token: "tok", host: "freehire.me", base: srv.URL, http: &http.Client{Timeout: time.Second}}
	if err := p.PurgeJob(context.Background(), "a-job-bwbio6jg"); err == nil {
		t.Fatal("want an error")
	}
}

func TestPurgerFromEnvNeedsEverything(t *testing.T) {
	t.Setenv("CLOUDFLARE_ZONE_ID", "z1")
	t.Setenv("CLOUDFLARE_PURGE_TOKEN", "")
	t.Setenv("FRONTEND_ORIGIN", "https://freehire.me")
	if PurgerFromEnv() != nil {
		t.Fatal("no token must mean no purger")
	}
	t.Setenv("CLOUDFLARE_PURGE_TOKEN", "tok")
	p, ok := PurgerFromEnv().(*cloudflarePurger)
	if !ok || p.host != "freehire.me" {
		t.Fatalf("got %+v", p)
	}
}
