package sources

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// proxiedProbe is a provider we can safely rewire in tests without a live client.
const proxiedProbe = "eightfold"

// sameSource reports whether a and b are the same build of a source. It is a == b, which panics
// on an adapter struct that holds a func (jobkorea's clock); there every other field is compared.
func sameSource(a, b Source) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return false
	}
	if va.Comparable() {
		return a == b
	}
	for i := range va.NumField() {
		if va.Field(i).Kind() != reflect.Func && !va.Field(i).Equal(vb.Field(i)) {
			return false
		}
	}
	return true
}

func TestApplyProxyEgressNoopWhenUnset(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "")

	registry := All(NewClient())
	before := registry[proxiedProbe]

	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatalf("unset proxy should be a no-op, got %v", err)
	}
	if registry[proxiedProbe] != before {
		t.Error("unset proxy must leave the proxied provider on the direct client")
	}
}

func TestApplyProxyEgressRewiresProxiedProviderOnly(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")

	registry := All(NewClient())
	proxiedBefore := map[string]Source{}
	for name := range proxiedProviders {
		proxiedBefore[name] = registry[name]
	}
	directBefore := registry["greenhouse"] // not in proxiedProviders

	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatalf("valid proxy: %v", err)
	}
	for name, before := range proxiedBefore {
		if sameSource(registry[name], before) {
			t.Errorf("proxied provider %q must be rewired onto the proxy client", name)
		}
	}
	if registry["greenhouse"] != directBefore {
		t.Error("a non-proxied provider must stay on the direct client")
	}
}

// unstop needs both at once: its site refuses the crawl host, and one of its pages is several
// megabytes. A long-timeout client built from scratch would lose the proxy, and the proxied client
// alone gives up after the standard 15 s.
func TestApplyProxyEgressKeepsUnstopOnTheLongTimeout(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")
	shared := NewClient()
	registry := All(shared)
	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatalf("valid proxy: %v", err)
	}
	src, ok := registry["unstop"].(unstop)
	if !ok {
		t.Fatalf("unstop is %T", registry["unstop"])
	}
	paced, ok := src.http.(rateLimitedJSONGetter)
	if !ok {
		t.Fatalf("unstop's getter is %T, want the paced one", src.http)
	}
	c, ok := paced.inner.(*Client)
	if !ok {
		t.Fatalf("unstop's client is %T, want *Client", paced.inner)
	}
	if c.httpClient.Timeout != longTimeout {
		t.Errorf("httpClient.Timeout = %v, want %v", c.httpClient.Timeout, longTimeout)
	}
	tr, ok := c.httpClient.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatal("unstop's client has no proxy")
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, unstopListURL, nil)
	if got, err := tr.Proxy(req); err != nil || got.Host != "proxy.example:8080" {
		t.Errorf("proxy = %v, %v; want proxy.example:8080", got, err)
	}
	if shared.httpClient.Timeout == longTimeout {
		t.Error("withLongTimeout must not change the shared client")
	}
}

// hh's detail pages are captcha-walled through the proxy (DDoS-Guard) while working fine on the
// direct IP; detail hydration moved to the Scrapling tier instead (scraplingtier.go), so hh no
// longer belongs in proxiedProviders at all — not even for listing, which was measured working
// directly.
func TestApplyProxyEgressLeavesHHOnTheDirectClient(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")

	registry := All(NewClient())
	before := registry["hh"]

	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatalf("valid proxy: %v", err)
	}
	if registry["hh"] != before {
		t.Error("hh must stay on the direct client; it is no longer a proxied provider")
	}
}

// trakstar's edge refuses the crawl host's IP on every path and serves the proxy, so the whole
// crawl rides the fixed exit — one stateless feed GET per board needs no rotating exit — and
// ClientFor hands the harvest prober the same lane.
func TestApplyProxyEgressSendsTrakstarThroughTheFixedExit(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user-rotate:pass@p.example:80")
	registry := All(NewClient())
	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatalf("valid proxy: %v", err)
	}
	src, ok := registry["trakstar"].(trakstar)
	if !ok {
		t.Fatalf("trakstar is %T", registry["trakstar"])
	}
	c, ok := src.http.(*Client)
	if !ok {
		t.Fatalf("trakstar's client is %T, want *Client", src.http)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://acme.hire.trakstar.com/jobfeeds/acme", nil)
	for name, hc := range map[string]*http.Client{"crawl": c.httpClient, "ClientFor": mustClientFor(t, "trakstar").httpClient} {
		tr, ok := hc.Transport.(*http.Transport)
		if !ok || tr.Proxy == nil {
			t.Fatalf("%s lane has no proxy", name)
		}
		if got, err := tr.Proxy(req); err != nil || got == nil || got.Host != "proxy.example:8080" {
			t.Errorf("%s lane proxy = %v (%v), want proxy.example:8080", name, got, err)
		}
		if tr.DisableKeepAlives {
			t.Errorf("%s lane has keep-alives off; the fixed exit keeps its pool", name)
		}
	}
}

func mustClientFor(t *testing.T, provider string) *Client {
	t.Helper()
	c, err := ClientFor(provider)
	if err != nil {
		t.Fatalf("ClientFor(%q): %v", provider, err)
	}
	return c
}

func TestApplyProxyEgressInvalidURLFailsWithoutLeakingCreds(t *testing.T) {
	// A control character makes url.Parse fail; the password must not surface in the error.
	t.Setenv("SOURCES_PROXY_URL", "http://user:sup3rsecret@proxy.example:8080/\x7f")

	err := ApplyProxyEgress(All(NewClient()))
	if err == nil {
		t.Fatal("expected a set-but-invalid proxy URL to error")
	}
	if strings.Contains(err.Error(), "sup3rsecret") {
		t.Errorf("error leaked the proxy password: %v", err)
	}
}

func TestRedactProxyStripsPassword(t *testing.T) {
	cases := []string{
		"http://user:sup3rsecret@proxy.example:8080",
		"http://user:sup3rsecret@proxy.example:8080/\x7f", // unparseable tail
	}
	for _, in := range cases {
		if got := redactProxy(in); strings.Contains(got, "sup3rsecret") {
			t.Errorf("redactProxy(%q) = %q, still contains the password", in, got)
		}
	}
}

// naukri's posting API refuses the one fixed proxy exit ("recaptcha required") and serves the
// rotating gateway, a fresh exit per request, and clearancejobs refuses an exit after a few dozen
// pages; every other proxied provider keeps the fixed exit, and without a rotating gateway naukri
// keeps it too.
func TestProxyForSendsOnlyTheRotatingProvidersThroughTheGateway(t *testing.T) {
	fixed, _ := url.Parse("http://user:pass@203.0.113.7:5987")
	rotating, _ := url.Parse("http://user-rotate:pass@p.example:80")
	if got := proxyFor("naukri", fixed, rotating); got != rotating {
		t.Errorf("naukri proxy = %v, want the rotating gateway", got)
	}
	if got := proxyFor("workable", fixed, rotating); got != rotating {
		t.Errorf("workable proxy = %v, want the rotating gateway", got)
	}
	if got := proxyFor("clearancejobs", fixed, rotating); got != rotating {
		t.Errorf("clearancejobs proxy = %v, want the rotating gateway", got)
	}
	if got := proxyFor("enlizt", fixed, rotating); got != fixed {
		t.Errorf("enlizt proxy = %v, want the fixed exit", got)
	}
	if got := proxyFor("trakstar", fixed, rotating); got != fixed {
		t.Errorf("trakstar proxy = %v, want the fixed exit", got)
	}
	if got := proxyFor("naukri", fixed, nil); got != fixed {
		t.Errorf("naukri without a gateway = %v, want the fixed exit", got)
	}
}

func TestApplyProxyEgressRefusesAnUnparseableRotatingGateway(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user:sup3rsecret@proxy.example:80/\x7f")
	err := ApplyProxyEgress(All(NewClient()))
	if err == nil || strings.Contains(err.Error(), "sup3rsecret") {
		t.Fatalf("err = %v, want a refusal that does not print the password", err)
	}
}

// workable crawls on the direct IP and retries a refused request through its proxy lane. That
// lane used to be the one fixed exit every caller shares, so a harvest that drove it into an
// 18-hour 429 (2026-10-24) left the crawl's retries nowhere to go. A rotating provider's retry
// lane is the rotating gateway; every other refusal-retry provider keeps the fixed exit.
func TestClientForSendsAWorkableRetryThroughTheRotatingGateway(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@203.0.113.7:5987")
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user-rotate:pass@p.example:80")
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://apply.workable.com/api/v1/widget/accounts/acme", nil)
	for provider, wantHost := range map[string]string{"workable": "p.example:80", "teamtailor": "203.0.113.7:5987"} {
		c, err := ClientFor(provider)
		if err != nil {
			t.Fatalf("ClientFor(%q): %v", provider, err)
		}
		tr, ok := c.refusalClient.Transport.(*http.Transport)
		if !ok || tr.Proxy == nil {
			t.Fatalf("%s: retry lane has no proxy", provider)
		}
		got, err := tr.Proxy(req)
		if err != nil || got == nil || got.Host != wantHost {
			t.Errorf("%s retry lane proxy = %v (%v), want host %s", provider, got, err, wantHost)
		}
		// The rotating lane must open a fresh tunnel per request or the gateway never rotates;
		// the fixed exit keeps its pool.
		if wantRotating := provider == "workable"; tr.DisableKeepAlives != wantRotating {
			t.Errorf("%s retry lane DisableKeepAlives = %v, want %v", provider, tr.DisableKeepAlives, wantRotating)
		}
	}
}

func TestApplyProxyEgressSendsRotatingProvidersThroughTheGateway(t *testing.T) {
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@203.0.113.7:5987")
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user-rotate:pass@p.example:80")
	registry := All(NewClient())
	if err := ApplyProxyEgress(registry); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.cake.me/x", nil)
	check := func(name string, hc *http.Client) {
		tr := hc.Transport.(*http.Transport)
		p, _ := tr.Proxy(req)
		if p == nil || p.Host != "p.example:80" || !tr.DisableKeepAlives {
			t.Errorf("%s lane proxy=%v keepalivesOff=%v, want p.example:80 and true", name, p, tr.DisableKeepAlives)
		}
	}
	check("cake", registry["cake"].(cake).http.(*Client).httpClient)
	jobkorea := registry["jobkorea"].(jobkorea).http.(*Client)
	check("jobkorea", jobkorea.httpClient)
	check("jobkorea stream", jobkorea.streamClient)
	check("workable retry", registry["workable"].(workable).http.(rateLimitedJSONGetter).inner.(*Client).refusalClient)
}
