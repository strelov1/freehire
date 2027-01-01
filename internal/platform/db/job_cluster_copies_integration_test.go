//go:build integration

// Integration test for ListJobCopies: the "openings across cities" list a collapsed job
// exposes — every open posting the anchor's OWNER represents, each with its own location,
// ordered by location.
//
// Membership is the duplicate closure, not a shared role_fingerprint, and it must be the same
// closure the geography union uses. A posting whose city the canon claims in search but whose
// row this list omits is a location a candidate can filter to and then not reach — which is
// half of what issue #2225 reported.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func setLocation(t *testing.T, pool *pgxpool.Pool, ext, loc string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"UPDATE jobs SET location = $1 WHERE external_id = $2", loc, ext); err != nil {
		t.Fatalf("set location %s: %v", ext, err)
	}
}

// copiesOf is the call under test, spelled once so the tests read as assertions.
func copiesOf(t *testing.T, q *Queries, anchorID int64) []ListJobCopiesRow {
	t.Helper()
	rows, err := q.ListJobCopies(context.Background(),
		ListJobCopiesParams{JobID: anchorID, MemberCap: 100, RowLimit: 100, RowOffset: 0})
	if err != nil {
		t.Fatalf("ListJobCopies(%d): %v", anchorID, err)
	}
	return rows
}

func TestListJobCopies_ReturnsTheOwnersOpenClosureByLocation(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	const fp = "role-dup"
	cities := map[string]string{"acme:1": "Moscow", "acme:2": "Kazan", "acme:3": "Perm"}
	for ext, city := range cities {
		mustUpsert(t, q, withFingerprint(ext, "Staff Engineer", fp))
		setLocation(t, pool, ext, city)
	}
	// An unrelated role and a closed member must not appear.
	mustUpsert(t, q, withFingerprint("acme:other", "Designer", "role-xyz"))
	mustUpsert(t, q, withFingerprint("acme:closed", "Staff Engineer", fp))

	anchorID, _ := dupOf(t, pool, "acme:1")
	for _, ext := range []string{"acme:2", "acme:3", "acme:closed"} {
		id, _ := dupOf(t, pool, ext)
		markDuplicate(t, pool, id, anchorID)
	}
	closedID, _ := dupOf(t, pool, "acme:closed")
	closeJob(t, pool, closedID)

	copies := copiesOf(t, q, anchorID)
	// The three open members, ordered by location (Kazan, Moscow, Perm), each with its own
	// location — the anchor itself included, the closed member excluded.
	if len(copies) != 3 {
		t.Fatalf("got %d copies, want 3 (open closure members)", len(copies))
	}
	if copies[0].Total != 3 {
		t.Errorf("total = %d, want 3 (whole open closure, pre-limit)", copies[0].Total)
	}
	for i, want := range []string{"Kazan", "Moscow", "Perm"} {
		if copies[i].Location != want {
			t.Errorf("copies[%d].Location = %q, want %q (ordered by location)", i, copies[i].Location, want)
		}
	}
}

// The case a role-fingerprint grouping could not express, and the one issue #2225 asked for
// by name: "expose all locations through its copies endpoint". A fuzzy-suppressed posting has
// a DIFFERENT fingerprint from its canon by construction — that is why the exact pass left it
// for the fuzzy pass — so grouping by fingerprint listed the canon alone.
func TestListJobCopies_IncludesAFuzzySuppressedPosting(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("cobs:calgary", "Sales Assistant", "fp-calgary"))
	mustUpsert(t, q, withFingerprint("cobs:chestermere", "Sales Assistant", "fp-chestermere"))
	setLocation(t, pool, "cobs:calgary", "Calgary")
	setLocation(t, pool, "cobs:chestermere", "Chestermere")

	canonID, _ := dupOf(t, pool, "cobs:calgary")
	hiddenID, _ := dupOf(t, pool, "cobs:chestermere")
	markFuzzy(t, q, testCompany, hiddenID, canonID)

	copies := copiesOf(t, q, canonID)
	if len(copies) != 2 {
		t.Fatalf("got %d copies, want 2 — the fuzzy-suppressed posting must be listed", len(copies))
	}
	for i, want := range []string{"Calgary", "Chestermere"} {
		if copies[i].Location != want {
			t.Errorf("copies[%d].Location = %q, want %q", i, copies[i].Location, want)
		}
	}
}

// A candidate can arrive on a SUPPRESSED posting by direct link — it stays readable by slug,
// which is exactly how issue #2225 was reported. Asking for its copies must answer with the
// whole group it belongs to, not with the fragment its own marker points at.
func TestListJobCopies_FromASuppressedPostingResolvesToItsOwner(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	// C --role--> B --fuzzy--> A, all open: a two-hop chain, so resolving only one hop up
	// would answer with B's fragment instead of A's whole group.
	mustUpsert(t, q, withFingerprint("chain:a", "Operations Coordinator", "fp-a"))
	mustUpsert(t, q, withFingerprint("chain:b", "Operations Coordinator", "fp-b"))
	mustUpsert(t, q, withFingerprint("chain:c", "Operations Coordinator", "fp-b"))
	setLocation(t, pool, "chain:a", "Toronto")
	setLocation(t, pool, "chain:b", "Belleville")
	setLocation(t, pool, "chain:c", "Scarborough")

	aID, _ := dupOf(t, pool, "chain:a")
	bID, _ := dupOf(t, pool, "chain:b")
	cID, _ := dupOf(t, pool, "chain:c")
	markDuplicate(t, pool, cID, bID)
	markFuzzy(t, q, testCompany, bID, aID)

	for _, anchor := range []struct {
		name string
		id   int64
	}{{"the owner", aID}, {"a one-hop member", bID}, {"a two-hop member", cID}} {
		t.Run(anchor.name, func(t *testing.T) {
			copies := copiesOf(t, q, anchor.id)
			if len(copies) != 3 {
				t.Fatalf("got %d copies, want the owner's whole closure (3)", len(copies))
			}
			for i, want := range []string{"Belleville", "Scarborough", "Toronto"} {
				if copies[i].Location != want {
					t.Errorf("copies[%d].Location = %q, want %q", i, copies[i].Location, want)
				}
			}
		})
	}
}

// A row that represents nobody answers with itself. The detail page gates its "other
// locations" tab on a total above one, so one row reads as "no other locations" there — the
// same outcome the old fingerprint grouping produced by returning nothing, with a simpler rule.
func TestListJobCopies_ARowRepresentingNobodyReturnsItself(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("acme:solo", "Untagged", ""))
	setLocation(t, pool, "acme:solo", "Lisbon")

	soloID, _ := dupOf(t, pool, "acme:solo")
	copies := copiesOf(t, q, soloID)
	if len(copies) != 1 || copies[0].Location != "Lisbon" {
		t.Fatalf("copies = %+v, want just the row itself", copies)
	}
	if copies[0].Total != 1 {
		t.Errorf("total = %d, want 1", copies[0].Total)
	}
}

// An anchor inside a marker cycle has no owner to resolve to. Unlike the closure geography
// queries — whose seed is rows that are nobody's duplicate, which makes a cycle unreachable —
// this one is HANDED an arbitrary id, so the depth bound is what has to stop the upward walk.
func TestListJobCopies_AMarkerCycleTerminates(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("loop:a", "Staff Engineer", "fp-loop-a"))
	mustUpsert(t, q, withFingerprint("loop:b", "Staff Engineer", "fp-loop-b"))
	aID, _ := dupOf(t, pool, "loop:a")
	bID, _ := dupOf(t, pool, "loop:b")
	markFuzzy(t, q, testCompany, aID, bID)
	markFuzzy(t, q, testCompany, bID, aID)

	if copies := copiesOf(t, q, aID); len(copies) != 0 {
		t.Errorf("a cycle resolves to no owner and must list nothing; got %d copies", len(copies))
	}
}

// The walk stops at the cap, so a group of thousands costs no more than a group of the cap's
// size. Every page comes out of that walked set, and Capped says the total is a lower bound.
func TestListJobCopies_StopsAtTheMemberCap(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("acme:1", "Staff Engineer", "role-cap"))
	setLocation(t, pool, "acme:1", "Toronto")
	anchorID, _ := dupOf(t, pool, "acme:1")
	for ext, city := range map[string]string{"acme:2": "Rome", "acme:3": "Oslo", "acme:4": "Lima", "acme:5": "Cairo"} {
		mustUpsert(t, q, withFingerprint(ext, "Staff Engineer", "role-cap"))
		setLocation(t, pool, ext, city)
		id, _ := dupOf(t, pool, ext)
		markDuplicate(t, pool, id, anchorID)
	}

	for _, tc := range []struct {
		cap    int32
		total  int
		capped bool
	}{
		{cap: 3, total: 3, capped: true},
		{cap: 5, total: 5, capped: false},
	} {
		var cities []string
		const pageSize = 2
		for offset := int32(0); len(cities) <= tc.total; offset += pageSize {
			rows, err := q.ListJobCopies(context.Background(), ListJobCopiesParams{
				JobID: anchorID, MemberCap: tc.cap, RowLimit: pageSize, RowOffset: offset,
			})
			if err != nil {
				t.Fatalf("cap %d offset %d: %v", tc.cap, offset, err)
			}
			if len(rows) == 0 {
				break
			}
			if rows[0].Total != int64(tc.total) || rows[0].Capped != tc.capped {
				t.Errorf("cap %d offset %d: total %d capped %t, want %d %t",
					tc.cap, offset, rows[0].Total, rows[0].Capped, tc.total, tc.capped)
			}
			for _, row := range rows {
				cities = append(cities, row.Location)
			}
		}
		// The pages neither repeat an opening nor skip one, and run by location.
		if len(cities) != tc.total || !slices.IsSorted(cities) || len(slices.Compact(slices.Clone(cities))) != tc.total {
			t.Errorf("cap %d: the pages list %v, want %d different cities in order", tc.cap, cities, tc.total)
		}
	}
}

// A closed posting keeps its marker, so a group can hold thousands of closed members and few open
// ones, or none. Reading each closed member's row to drop it took ~12 s for a group of nine
// thousand on prod (2026-12-24); jobs_open_duplicate_of_idx (0357) keeps them out of the walk. The
// test counts the rows the generated statement reads, never time, and sets no planner setting.
func TestListJobCopies_DoesNotReadClosedMembers(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	truncate(t, pool)

	// Job 0 owns jobs 1 to `members`, all but the first `open` of them closed. The rest are open
	// pairs, which make the open rows and the marked rows as plentiful as on prod: without them the
	// planner finds the few open rows through an index that has nothing to do with the group.
	const members, open, others = 4000, 5, 12000
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description)
		SELECT 'greenhouse', 'acme:' || g, 'https://example.test/' || g, 'Store Clerk', 'slug-' || g, 'Acme', 'acme', 'Body'
		FROM generate_series(0, $1::int) g`, members+others); err != nil {
		t.Fatalf("load: %v", err)
	}
	ownerID, _ := dupOf(t, pool, "acme:0")
	if _, err := pool.Exec(ctx, `UPDATE jobs SET
			duplicate_of_role = CASE WHEN id <= $1::bigint + $2 THEN $1 ELSE id - 1 END,
			closed_at = CASE WHEN id > $1 + $3 AND id <= $1 + $2 THEN now() END
		WHERE id > $1 AND (id <= $1 + $2 OR (id - $1) % 2 = 0)`, ownerID, members, open); err != nil {
		t.Fatalf("mark and close the members: %v", err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE jobs`); err != nil {
		t.Fatal(err)
	}

	if got := len(copiesOf(t, New(pool), ownerID)); got != open+1 {
		t.Fatalf("listed %d openings, want the owner and its %d open members", got, open)
	}
	// Each listed opening is read a few times: by the walk up, the walk down and the final join.
	read, shape := explainRowsRead(t, pool, "jobs", listJobCopies, int32(1000), int32(0), int32(50), ownerID)
	if bound := float64(10 * (open + 1)); read > bound {
		t.Errorf("listing %d openings read %.0f jobs rows, want at most %.0f: the walk reads the closed members. Plan: %s",
			open+1, read, bound, shape)
	}
}

// Only an opening the list shows takes a place under the cap: a closed owner and a private member
// neither push an opening out nor mark a complete list as partial.
func TestListJobCopies_OnlyListedMembersCountTowardsTheCap(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("acme:owner", "Staff Engineer", "role-mixed"))
	ownerID, _ := dupOf(t, pool, "acme:owner")
	for _, ext := range []string{"acme:private", "acme:open-1", "acme:open-2", "acme:open-3"} {
		mustUpsert(t, q, withFingerprint(ext, "Staff Engineer", "role-mixed"))
		id, _ := dupOf(t, pool, ext)
		markDuplicate(t, pool, id, ownerID)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE jobs SET
			closed_at = CASE WHEN external_id = 'acme:owner' THEN now() END,
			is_private = external_id = 'acme:private'
		WHERE external_id IN ('acme:owner', 'acme:private')`); err != nil {
		t.Fatalf("close the owner and hide a member: %v", err)
	}

	for memberCap, want := range map[int32]struct {
		total  int64
		capped bool
	}{3: {total: 3}, 2: {total: 2, capped: true}} {
		rows, err := q.ListJobCopies(context.Background(),
			ListJobCopiesParams{JobID: ownerID, MemberCap: memberCap, RowLimit: 100})
		if err != nil {
			t.Fatalf("cap %d: %v", memberCap, err)
		}
		if int64(len(rows)) != want.total || rows[0].Total != want.total || rows[0].Capped != want.capped {
			t.Errorf("cap %d: rows = %+v, want %d of them, capped %t", memberCap, rows, want.total, want.capped)
		}
	}
}

// An offset past the end is an empty page, never an error. The handler clamps into int32 via
// pageParamsBounded (TestOffsetIsParsedOnlyByTheSharedHelper pins that it must), but the query
// has to survive the clamped extreme too — this endpoint is public and unauthenticated, and it
// once answered 500 where every other list endpoint answers with nothing.
func TestListJobCopies_AnOffsetPastTheEndIsAnEmptyPage(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	mustUpsert(t, q, withFingerprint("acme:1", "Staff Engineer", "role-page"))
	mustUpsert(t, q, withFingerprint("acme:2", "Staff Engineer", "role-page"))
	anchorID, _ := dupOf(t, pool, "acme:1")
	otherID, _ := dupOf(t, pool, "acme:2")
	markDuplicate(t, pool, otherID, anchorID)

	for _, offset := range []int32{2, 1 << 30, 1<<31 - 1} {
		rows, err := q.ListJobCopies(context.Background(),
			ListJobCopiesParams{JobID: anchorID, MemberCap: 100, RowLimit: 100, RowOffset: offset})
		if err != nil {
			t.Fatalf("offset %d must yield an empty page, not an error: %v", offset, err)
		}
		if len(rows) != 0 {
			t.Errorf("offset %d returned %d rows, want none", offset, len(rows))
		}
	}
}

// A private job (jd-tailor-intake: a pasted JD or an unrecognized-URL scrape) must never
// surface in a PUBLIC job's copies list, even when it is inside the same closure — that would
// hand the private job's slug and location/url to anyone browsing an unrelated public posting,
// defeating the point of never listing or indexing it.
func TestListJobCopies_ExcludesPrivateJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	const fp = "role-priv"
	mustUpsert(t, q, withFingerprint("acme:pub", "Staff Engineer", fp))
	mustUpsert(t, q, withFingerprint("acme:priv", "Staff Engineer", fp))
	if _, err := pool.Exec(ctx, "UPDATE jobs SET is_private = true WHERE external_id = $1", "acme:priv"); err != nil {
		t.Fatalf("mark private: %v", err)
	}

	anchorID, _ := dupOf(t, pool, "acme:pub")
	privID, _ := dupOf(t, pool, "acme:priv")
	markDuplicate(t, pool, privID, anchorID)

	copies := copiesOf(t, q, anchorID)
	if len(copies) != 1 {
		t.Fatalf("copies = %+v, want only the public job", copies)
	}
	var isPrivate bool
	if err := pool.QueryRow(ctx,
		"SELECT is_private FROM jobs WHERE public_slug = $1", copies[0].PublicSlug).Scan(&isPrivate); err != nil {
		t.Fatalf("read %s: %v", copies[0].PublicSlug, err)
	}
	if isPrivate {
		t.Errorf("copies included a private job (%s)", copies[0].PublicSlug)
	}
}
