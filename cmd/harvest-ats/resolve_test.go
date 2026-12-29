package main

import (
	"errors"
	"testing"
)

func TestCareersLink(t *testing.T) {
	cases := []struct {
		name string
		html string
		base string
		want string
	}{
		{
			name: "relative careers href resolved against base",
			html: `<nav><a href="/company/careers">Careers</a></nav>`,
			base: "https://acme.com",
			want: "https://acme.com/company/careers",
		},
		{
			name: "absolute jobs href by link text",
			html: `<a href="https://jobs.acme.com">Open Roles</a><a href="https://acme.com/jobs">Jobs</a>`,
			base: "https://acme.com",
			want: "https://jobs.acme.com",
		},
		{
			name: "no careers link",
			html: `<a href="/about">About</a><a href="/blog">Blog</a>`,
			base: "https://acme.com",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := careersLink(tc.html, tc.base); got != tc.want {
				t.Errorf("careersLink = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	t.Run("a regional board carries its region", func(t *testing.T) {
		fetch := func(string) (string, error) { return `<a href="https://jobs.eu.lever.co/acme">Apply</a>`, nil }
		h, ok := resolve("https://acme.com", fetch)
		if !ok || h.slug != "acme" || h.region != "eu" {
			t.Fatalf("resolve = (%+v, %v), want the eu board acme", h, ok)
		}
	})

	t.Run("detects on a careers path the homepage links to nothing", func(t *testing.T) {
		pages := map[string]string{
			"https://acme.com":         `<a href="/careers">Careers</a>`,
			"https://acme.com/careers": `<a href="https://jobs.lever.co/acme">Apply</a>`,
		}
		fetch := func(u string) (string, error) { return pages[u], nil }
		h, ok := resolve("https://acme.com", fetch)
		if !ok || h.provider != "lever" || h.slug != "acme" {
			t.Fatalf("resolve = (%+v, %v), want (lever,acme,true)", h, ok)
		}
	})

	t.Run("detects directly on the homepage", func(t *testing.T) {
		fetch := func(u string) (string, error) {
			if u == "https://acme.com" {
				return `<script src="https://boards.greenhouse.io/embed/job_board/js?for=acme"></script>`, nil
			}
			return "", nil
		}
		h, ok := resolve("https://acme.com", fetch)
		if !ok || h.provider != "greenhouse" || h.slug != "acme" {
			t.Fatalf("resolve = (%+v, %v), want (greenhouse,acme,true)", h, ok)
		}
	})

	t.Run("no ats anywhere yields ok=false", func(t *testing.T) {
		fetch := func(u string) (string, error) { return `<p>hiring soon</p>`, nil }
		if _, ok := resolve("https://acme.com", fetch); ok {
			t.Fatal("resolve ok = true, want false")
		}
	})

	t.Run("detects on a separate careers host guess", func(t *testing.T) {
		pages := map[string]string{
			"https://acme.com":         `<p>welcome, no careers link here</p>`,
			"https://careers.acme.com": `<a href="https://jobs.lever.co/acme">Apply</a>`,
		}
		fetch := func(u string) (string, error) { return pages[u], nil }
		h, ok := resolve("https://acme.com", fetch)
		if !ok || h.provider != "lever" || h.slug != "acme" {
			t.Fatalf("resolve = (%+v, %v), want (lever,acme,true)", h, ok)
		}
	})

	t.Run("follows one deeper hop to the vacancies page", func(t *testing.T) {
		pages := map[string]string{
			"https://acme.com":                          `<a href="/careers">Careers</a>`,
			"https://acme.com/careers":                  `<a href="/careers/current-openings">Current Openings</a>`,
			"https://acme.com/careers/current-openings": `<a href="https://jobs.ashbyhq.com/acme">Apply</a>`,
		}
		fetch := func(u string) (string, error) { return pages[u], nil }
		h, ok := resolve("https://acme.com", fetch)
		if !ok || h.provider != "ashby" || h.slug != "acme" {
			t.Fatalf("resolve = (%+v, %v), want (ashby,acme,true)", h, ok)
		}
	})

	t.Run("detects a career site that is itself the board", func(t *testing.T) {
		// No ATS host anywhere on the page — the platform's fingerprint names the provider and
		// the careers host is the board, which is how these adapters key external_id.
		pages := map[string]string{
			"https://intuit.com":      `<a href="https://jobs.intuit.com">Careers</a>`,
			"https://jobs.intuit.com": `<html><head><script src="/assets/talentbrew/app.js"></script></head></html>`,
		}
		fetch := func(u string) (string, error) { return pages[u], nil }
		h, ok := resolve("https://intuit.com", fetch)
		if !ok || h.provider != "radancy" || h.slug != "jobs.intuit.com" {
			t.Fatalf("resolve = (%+v, %v), want (radancy,jobs.intuit.com,true)", h, ok)
		}
	})

	t.Run("dead homepage skips career-path probes", func(t *testing.T) {
		var calls int
		fetch := func(u string) (string, error) {
			calls++
			if u == "https://acme.com" {
				return "", errors.New("dial tcp: no such host")
			}
			return `<a href="https://jobs.lever.co/acme">Jobs</a>`, nil // would resolve if probed
		}
		if _, ok := resolve("https://acme.com", fetch); ok {
			t.Fatal("resolve ok = true, want false (homepage was dead)")
		}
		if calls != 1 {
			t.Errorf("fetch called %d times, want 1 (no path probes after a dead homepage)", calls)
		}
	})
}
