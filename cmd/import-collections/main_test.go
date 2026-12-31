package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/job/collections"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/scraplingfetch"
)

// planScoped matches each collection's candidates against existing companies and emits a
// write only for companies whose managed-tag set actually changes, preserving any
// unmanaged tags. `google` is the known bigtech member and `acme-startup` a yc-only
// match, so the test does not depend on the exact hand list beyond google being in it.
func TestPlan(t *testing.T) {
	rows := []db.ListCompanyCollectionsRow{
		{Slug: "google", Collections: []string{}},               // bigtech (hand list)
		{Slug: "acme-startup", Collections: []string{"custom"}}, // yc match, unmanaged tag preserved
		{Slug: "nytimes", Collections: []string{}},              // matches nothing → no write
		{Slug: "oldyc", Collections: []string{"yc"}},            // no longer matched → yc dropped
	}
	resolved := map[string][]collections.Record{
		"yc":      slugRecords([]string{"Acme Startup", "Unknown Co"}), // "Acme Startup" → acme-startup; "Unknown Co" → none
		"bigtech": slugRecords(collections.BigTechSlugs),
		"unicorn": nil,
	}

	got := planScoped(rows, nil, resolved, collections.All)

	writeBySlug := map[string][]string{}
	for _, w := range got.writes {
		writeBySlug[w.Slug] = w.Collections
	}

	if c := writeBySlug["google"]; !reflect.DeepEqual(c, []string{"bigtech"}) {
		t.Errorf("google write = %#v, want [bigtech]", c)
	}
	if c := writeBySlug["acme-startup"]; !reflect.DeepEqual(c, []string{"custom", "yc"}) {
		t.Errorf("acme-startup write = %#v, want [custom yc]", c)
	}
	if c, ok := writeBySlug["oldyc"]; !ok || len(c) != 0 {
		t.Errorf("oldyc write = %#v (ok=%v), want [] (yc dropped)", c, ok)
	}
	if _, ok := writeBySlug["nytimes"]; ok {
		t.Errorf("nytimes should not be rewritten (no managed match), got %v", writeBySlug["nytimes"])
	}

	if s := got.stats["yc"]; s.Matched != 1 || s.Unmatched != 1 {
		t.Errorf("yc stats = %+v, want {matched:1 unmatched:1}", s)
	}
	if s := got.stats["bigtech"]; s.Matched != 1 { // only google (of the rows) is in the hand list
		t.Errorf("bigtech matched = %d, want 1", s.Matched)
	}
}

// A company keeps an unmanaged tag through reconciliation even when it gains a
// managed one.
func TestPlan_PreservesUnmanagedTag(t *testing.T) {
	rows := []db.ListCompanyCollectionsRow{
		{Slug: "google", Collections: []string{"custom"}},
	}
	// google gains bigtech from the hand list; no yc/unicorn candidates.
	got := planScoped(rows, nil, map[string][]collections.Record{"bigtech": slugRecords(collections.BigTechSlugs)}, collections.All)
	if len(got.writes) != 1 {
		t.Fatalf("writes = %d, want 1", len(got.writes))
	}
	c := got.writes[0].Collections
	sort.Strings(c)
	if !reflect.DeepEqual(c, []string{"bigtech", "custom"}) {
		t.Errorf("collections = %#v, want [bigtech custom]", c)
	}
}

// The list says "JPMorgan Chase"; that page was merged into jp-morgan-chase, which must keep the tag.
func TestPlan_KeepsTheTagOfAMergedCompany(t *testing.T) {
	rows := []db.ListCompanyCollectionsRow{{Slug: "jp-morgan-chase", Collections: []string{"fortune500"}}, {Slug: "acme"}}
	merged := mergedInto([]db.ListCompanySlugAliasesRow{
		{FoldedKey: "jpmorganchase", CanonicalSlug: "jp-morgan-chase"},
		{FoldedKey: "jpmorganchase", CanonicalSlug: "zz-second"},
	})
	got := planScoped(rows, merged, map[string][]collections.Record{"fortune500": slugRecords([]string{"JPMorgan Chase"})}, collections.All)
	if len(got.writes) != 0 || got.stats["fortune500"].Matched != 1 {
		t.Errorf("writes = %+v, matched = %d, want none and 1", got.writes, got.stats["fortune500"].Matched)
	}
}

// credentialRows is a catalogue shaped for the gate tests: a UK-headquartered
// single-token company, a multinational that merely hires in the UK, and a
// two-token British company.
func credentialRows() []db.ListCompanyCollectionsRow {
	return []db.ListCompanyCollectionsRow{
		{Slug: "monzo", Countries: []string{"GB"}, HqCountry: pgtype.Text{String: "GB", Valid: true}},
		{Slug: "apple", Countries: []string{"GB", "US"}, HqCountry: pgtype.Text{String: "US", Valid: true}},
		{Slug: "acme-robotics", Countries: []string{"GB"}},
	}
}

func tagsFor(p planResult, slug string) []string {
	for _, w := range p.writes {
		if w.Slug == slug {
			return w.Collections
		}
	}
	return nil
}

func TestPlan_CredentialMatchesThroughTheLegalSuffix(t *testing.T) {
	// "ACME ROBOTICS LIMITED" must reach acme-robotics, which plain normalize.Slug
	// would never do.
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "ACME ROBOTICS LIMITED", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if c := tagsFor(got, "acme-robotics"); !slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("acme-robotics tags = %v, want the UK credential", c)
	}
}

func TestPlan_CredentialAppliesTheSingleTokenHeadquartersRule(t *testing.T) {
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "MONZO LTD", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
			{Name: "APPLE LTD", Meta: map[string]string{"town": "Liverpool", "route": "Skilled Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if c := tagsFor(got, "monzo"); !slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("monzo tags = %v, want the UK credential", c)
	}
	if c := tagsFor(got, "apple"); slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("apple earned a credential from an unrelated APPLE LTD: %v", c)
	}
}

func TestPlan_CredentialNeedsAWorkRoute(t *testing.T) {
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "Temporary Worker - Seasonal Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if c := tagsFor(got, "acme-robotics"); slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("a seasonal-worker licence earned the skilled-worker credential: %v", c)
	}
}

func TestPlan_CredentialTakesTheWorkRouteAmongSeveral(t *testing.T) {
	// One organisation, several routes: the work route must win even when a
	// temporary one is listed first.
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "Temporary Worker - Creative Worker"}},
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if c := tagsFor(got, "acme-robotics"); !slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("acme-robotics tags = %v, want the UK credential", c)
	}
}

func TestPlan_CredentialDropsAnAmbiguousName(t *testing.T) {
	// Two organisations in different towns share a normalized name: it identifies
	// neither, so nobody is tagged.
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
			{Name: "Acme Robotics Limited", Meta: map[string]string{"town": "Leeds", "route": "Skilled Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if c := tagsFor(got, "acme-robotics"); slices.Contains(c, "uk-skilled-worker-sponsor") {
		t.Errorf("an ambiguous register name was granted: %v", c)
	}
	if s := got.stats["uk-skilled-worker-sponsor"]; s.Ambiguous == 0 {
		t.Error("the ambiguity guard did not report what it dropped")
	}
}

func TestPlan_EditorialMatchingUsesTheCatalogueSlugRule(t *testing.T) {
	// This once asserted that editorial collections keep matching on normalize.Slug, so a
	// dataset name carrying a legal form would not be "stripped into a different company's
	// slug". There is no different company: the catalogue keys by normalize.CompanySlug, so
	// acme-robotics-limited is a slug ingest cannot produce. Matching on it finds nothing and
	// says nothing — the collection simply holds fewer companies than it names.
	rows := []db.ListCompanyCollectionsRow{{Slug: "acme-robotics"}}
	got := planScoped(rows, nil, map[string][]collections.Record{"yc": slugRecords([]string{"Acme Robotics Limited"})}, collections.All)
	if c := tagsFor(got, "acme-robotics"); !slices.Contains(c, "yc") {
		t.Errorf("editorial match = %v, want it to include yc", c)
	}
}

func TestPlan_CountsGatedOutCandidates(t *testing.T) {
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "APPLE LTD", Meta: map[string]string{"town": "Liverpool", "route": "Skilled Worker"}},
		},
	}
	got := planScoped(credentialRows(), nil, resolved, collections.All)
	if s := got.stats["uk-skilled-worker-sponsor"]; s.Gated != 1 {
		t.Errorf("gated = %d, want 1 (apple matched by name but failed the gate)", s.Gated)
	}
}

func TestPlan_ReportsHQCountryCoverage(t *testing.T) {
	// The dry run is read for this number: the single-token credential rule is only
	// as good as hq_country's coverage.
	got := planScoped(credentialRows(), nil, nil, collections.All)
	if got.withHQCountry != 2 {
		t.Errorf("withHQCountry = %d, want 2 of 3 rows", got.withHQCountry)
	}
}

func TestPlan_FlagsACollapseAsUnsafe(t *testing.T) {
	// A source that parses fine but matches nobody is the failure the fetch and
	// empty-parse aborts cannot see: GOV.UK renaming a route value leaves 142k rows
	// intact, gates every one of them out, and Reconcile then strips the credential
	// from every company that held it. Exit 0, no error, tag gone.
	rows := []db.ListCompanyCollectionsRow{
		{Slug: "monzo", Collections: []string{"uk-skilled-worker-sponsor"}, Countries: []string{"GB"}, HqCountry: pgtype.Text{String: "GB", Valid: true}},
		{Slug: "acme-robotics", Collections: []string{"uk-skilled-worker-sponsor"}, Countries: []string{"GB"}},
	}
	// The register still parses, but every row is on a route the gate refuses.
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "MONZO LTD", Meta: map[string]string{"town": "London", "route": "WORKER: SKILLED"}},
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "WORKER: SKILLED"}},
		},
	}
	got := planScoped(rows, nil, resolved, collections.All)
	if len(got.collapsed) == 0 {
		t.Fatal("a tag losing every one of its holders was not flagged")
	}
	if c := got.collapsed[0]; c.slug != "uk-skilled-worker-sponsor" || c.had != 2 || c.keeps != 0 {
		t.Errorf("collapse = %+v, want uk-skilled-worker-sponsor had=2 keeps=0", c)
	}
}

func TestPlan_DoesNotFlagAHealthyRun(t *testing.T) {
	rows := []db.ListCompanyCollectionsRow{
		{Slug: "monzo", Collections: []string{"uk-skilled-worker-sponsor"}, Countries: []string{"GB"}, HqCountry: pgtype.Text{String: "GB", Valid: true}},
		{Slug: "acme-robotics", Collections: []string{"uk-skilled-worker-sponsor"}, Countries: []string{"GB"}},
	}
	resolved := map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {
			{Name: "MONZO LTD", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
			{Name: "ACME ROBOTICS LTD", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
		},
	}
	if got := planScoped(rows, nil, resolved, collections.All); len(got.collapsed) != 0 {
		t.Errorf("a healthy run was flagged as a collapse: %+v", got.collapsed)
	}
}

func TestPlan_DoesNotFlagATagNobodyHeld(t *testing.T) {
	// First run of a new credential: nothing held it, so losing nothing is not a
	// collapse. Without this the guard would block every new collection's first run.
	rows := []db.ListCompanyCollectionsRow{{Slug: "monzo", Countries: []string{"US"}}}
	got := planScoped(rows, nil, map[string][]collections.Record{
		"uk-skilled-worker-sponsor": {{Name: "SOMEONE ELSE LTD", Meta: map[string]string{"route": "Skilled Worker"}}},
	}, collections.All)
	if len(got.collapsed) != 0 {
		t.Errorf("a tag nobody held was flagged: %+v", got.collapsed)
	}
}

func TestPlan_FlagsAMajorityLossNotJustATotalOne(t *testing.T) {
	// A truncated upstream snapshot is a partial wipe with no error either.
	rows := make([]db.ListCompanyCollectionsRow, 0, 10)
	for _, s := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		rows = append(rows, db.ListCompanyCollectionsRow{
			Slug: s, Collections: []string{"uk-skilled-worker-sponsor"},
			Countries: []string{"GB"}, HqCountry: pgtype.Text{String: "GB", Valid: true},
		})
	}
	// Only two of the ten survive the truncated register.
	resolved := map[string][]collections.Record{"uk-skilled-worker-sponsor": {
		{Name: "a", Meta: map[string]string{"town": "London", "route": "Skilled Worker"}},
		{Name: "b", Meta: map[string]string{"town": "Leeds", "route": "Skilled Worker"}},
	}}
	if got := planScoped(rows, nil, resolved, collections.All); len(got.collapsed) == 0 {
		t.Error("losing 8 of 10 holders was not flagged")
	}
}

func TestClientFor_UsesDirectWhenNoProxyConfigured(t *testing.T) {
	direct := &http.Client{}
	if got := clientFor("us-h1b-sponsor", direct, nil); got != direct {
		t.Error("clientFor did not fall back to direct when no proxy client was built")
	}
}

func TestClientFor_UsesProxiedForAnAllowlistedSlug(t *testing.T) {
	// Both registers refuse a plain client from our hosts (see proxiedCollectionSlugs).
	direct, proxied := &http.Client{}, &http.Client{}
	for _, slug := range []string{"us-h1b-sponsor", "ca-lmia-employer"} {
		if got := clientFor(slug, direct, proxied); got != proxied {
			t.Errorf("clientFor did not route %s through the proxy", slug)
		}
	}
}

func TestClientFor_UsesDirectForANonAllowlistedSlug(t *testing.T) {
	// uk-skilled-worker-sponsor has never needed the proxy; a proxy configured for
	// the US register must not silently reroute an unrelated collection's egress.
	direct, proxied := &http.Client{}, &http.Client{}
	if got := clientFor("uk-skilled-worker-sponsor", direct, proxied); got != direct {
		t.Error("clientFor rerouted a non-allowlisted slug through the proxy")
	}
}

func TestProxiedClient_ReturnsNilWhenSOURCES_PROXY_URLIsUnset(t *testing.T) {
	t.Setenv("SCRAPLING_FETCH_URL", "")
	t.Setenv("SOURCES_PROXY_URL", "")
	got, err := proxiedClient(fetchTimeout)
	if err != nil {
		t.Fatalf("proxiedClient: %v", err)
	}
	if got != nil {
		t.Error("proxiedClient returned a non-nil client with SOURCES_PROXY_URL unset")
	}
}

func TestProxiedClient_BuildsAClientWhenSOURCES_PROXY_URLIsSet(t *testing.T) {
	t.Setenv("SCRAPLING_FETCH_URL", "")
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")
	got, err := proxiedClient(fetchTimeout)
	if err != nil {
		t.Fatalf("proxiedClient: %v", err)
	}
	if got == nil {
		t.Error("proxiedClient returned nil with SOURCES_PROXY_URL set")
	}
}

func TestProxiedClient_ErrorsOnAnUnparseableSOURCES_PROXY_URL(t *testing.T) {
	t.Setenv("SCRAPLING_FETCH_URL", "")
	t.Setenv("SOURCES_PROXY_URL", "not a url")
	if _, err := proxiedClient(fetchTimeout); err == nil {
		t.Error("proxiedClient accepted an invalid SOURCES_PROXY_URL")
	}
}

// TestFetchDataset_RejectsOversizeBody guards against an unbounded read: a
// misconfigured <SLUG>_DATASET_URL override or a misbehaving/compromised
// upstream returning a huge body must fail cleanly instead of buffering the
// whole response into memory on an unattended scheduled run.
func TestFetchDataset_RejectsOversizeBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, maxDatasetBody+1))
	}))
	defer srv.Close()

	if _, err := fetchDataset(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Error("fetchDataset accepted a body over maxDatasetBody, want an error")
	}
}

// TestFetchDataset_AcceptsBodyAtTheCap guards the boundary: a body of exactly
// maxDatasetBody bytes is a complete, legitimate dataset and must not be
// rejected as oversize.
func TestFetchDataset_AcceptsBodyAtTheCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, maxDatasetBody))
	}))
	defer srv.Close()

	body, err := fetchDataset(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("fetchDataset: %v", err)
	}
	if len(body) != maxDatasetBody {
		t.Errorf("len(body) = %d, want %d", len(body), maxDatasetBody)
	}
}

func TestPlanScoped_LeavesTagsOutsideTheScopeAlone(t *testing.T) {
	// A scoped run is how one collection is imported while another's upstream is
	// down: the unresolved collection must keep every holder it has, not be
	// reconciled off them as if its source had come back empty.
	rows := []db.ListCompanyCollectionsRow{
		{Slug: "acme", Collections: []string{"a16z-speedrun"}},
		{Slug: "stripe", Collections: []string{}},
	}
	sequoia, _ := collections.Lookup("sequoia")
	got := planScoped(rows, nil, map[string][]collections.Record{"sequoia": slugRecords([]string{"Stripe"})}, []collections.Collection{sequoia})

	if len(got.writes) != 1 || got.writes[0].Slug != "stripe" || !reflect.DeepEqual(got.writes[0].Collections, []string{"sequoia"}) {
		t.Errorf("writes = %#v, want only stripe → [sequoia]", got.writes)
	}
	if len(got.collapsed) != 0 {
		t.Errorf("collapsed = %#v, want none: a16z-speedrun is outside the scope", got.collapsed)
	}
}

func TestScopeOf(t *testing.T) {
	all, err := scopeOf("")
	if err != nil || len(all) != len(collections.All) {
		t.Errorf("scopeOf(\"\") = %d collections, %v; want the whole registry", len(all), err)
	}
	two, err := scopeOf("sequoia, accel")
	if err != nil || len(two) != 2 || two[0].Slug != "sequoia" || two[1].Slug != "accel" {
		t.Errorf("scopeOf(\"sequoia, accel\") = %#v, %v", two, err)
	}
	if _, err := scopeOf("sequoia,nope"); err == nil {
		t.Error("scopeOf accepted an unknown slug")
	}
}

func TestResolveEach_SkipsAFailedSourceAndKeepsTheRest(t *testing.T) {
	scope := []collections.Collection{{Slug: "uk"}, {Slug: "nl"}, {Slug: "dk"}}
	down := errors.New("status 503")
	resolved, failed := resolveEach(scope, func(c collections.Collection) ([]collections.Record, error) {
		if c.Slug == "nl" {
			return nil, down
		}
		return []collections.Record{{Name: "Acme " + c.Slug}}, nil
	})
	if len(resolved) != 2 || resolved["uk"] == nil || resolved["dk"] == nil {
		t.Errorf("resolved = %v, want uk and dk", resolved)
	}
	if len(failed) != 1 || failed[0].slug != "nl" || !errors.Is(failed[0].err, down) {
		t.Errorf("failed = %+v, want nl with its error", failed)
	}
}

func TestWithoutFailed_LeavesAFailedCollectionsTagsAlone(t *testing.T) {
	// The failed collection must leave the scope, not stay with no records: in scope
	// with nothing resolved, planScoped would reconcile its tag off every holder.
	scope := []collections.Collection{
		{Slug: "uk", Kind: collections.KindCredential},
		{Slug: "nl", Kind: collections.KindCredential},
	}
	narrowed := withoutFailed(scope, []resolveFailure{{slug: "nl", err: errors.New("down")}})
	rows := []db.ListCompanyCollectionsRow{{Slug: "adyen", Collections: []string{"nl"}}}
	p := planScoped(rows, nil, map[string][]collections.Record{"uk": {{Name: "Monzo"}}}, narrowed)
	if len(p.writes) != 0 {
		t.Errorf("writes = %+v, want none — adyen's nl tag must survive the outage", p.writes)
	}
}

func TestProxiedClient_PrefersTheScraplingTier(t *testing.T) {
	var got struct {
		Mode  string `json:"mode"`
		Proxy bool   `json:"proxy"`
	}
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"status":200,"url":"https://www.uscis.gov/","headers":{},"body":""}`))
	}))
	defer svc.Close()
	t.Setenv("SCRAPLING_FETCH_URL", svc.URL)
	t.Setenv("SCRAPLING_FETCH_TOKEN", "token")
	t.Setenv("SOURCES_PROXY_URL", "http://user:pass@proxy.example:8080")

	client, err := proxiedClient(fetchTimeout)
	if err != nil {
		t.Fatalf("proxiedClient: %v", err)
	}
	if _, ok := client.Transport.(*scraplingfetch.Transport); !ok {
		t.Fatalf("proxiedClient transport = %T, want the Scrapling tier", client.Transport)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://www.uscis.gov/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("get through the Scrapling tier: %v", err)
	}
	_ = resp.Body.Close()
	// uscis.gov refuses the Scrapling tier without its proxy too, so both options matter.
	if got.Mode != "http" || !got.Proxy {
		t.Errorf("Scrapling request mode=%q proxy=%v, want mode=http proxy=true", got.Mode, got.Proxy)
	}
}

func TestProxiedClient_ErrorsOnScraplingWithoutAToken(t *testing.T) {
	t.Setenv("SCRAPLING_FETCH_URL", "http://127.0.0.1:8098")
	t.Setenv("SCRAPLING_FETCH_TOKEN", "")
	if _, err := proxiedClient(fetchTimeout); err == nil {
		t.Error("proxiedClient accepted SCRAPLING_FETCH_URL without a token")
	}
}
