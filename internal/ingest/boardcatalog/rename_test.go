package boardcatalog

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

type fakeJobRenamer struct {
	canonical string   // ResolveCompanySlugAliases answer, "" for none
	asked     []string // the slugs it was asked for
	movedFrom []string // the slug each job carried; the job ids count up from 1
	jobsErr   error
	gotJobs   db.RenamePlaceholderBoardJobsParams
	aliases   []db.InsertCompanySlugAliasParams
	refreshed []int64 // the jobs whose role fingerprint was computed again
}

func (f *fakeJobRenamer) ResolveCompanySlugAliases(_ context.Context, slugs []string) ([]db.ResolveCompanySlugAliasesRow, error) {
	f.asked = slugs
	if f.canonical == "" {
		return nil, nil
	}
	return []db.ResolveCompanySlugAliasesRow{{CanonicalSlug: f.canonical}}, nil
}

func (f *fakeJobRenamer) RenamePlaceholderBoardJobs(_ context.Context, p db.RenamePlaceholderBoardJobsParams) ([]db.RenamePlaceholderBoardJobsRow, error) {
	f.gotJobs = p
	var rows []db.RenamePlaceholderBoardJobsRow
	for i, slug := range f.movedFrom {
		rows = append(rows, db.RenamePlaceholderBoardJobsRow{ID: int64(i + 1), OldSlug: slug})
	}
	return rows, f.jobsErr
}

func (f *fakeJobRenamer) ListRoleTexts(_ context.Context, ids []int64) ([]db.ListRoleTextsRow, error) {
	var rows []db.ListRoleTextsRow
	for _, id := range ids {
		rows = append(rows, db.ListRoleTextsRow{ID: id})
	}
	return rows, nil
}

func (f *fakeJobRenamer) SetRoleFingerprints(_ context.Context, p db.SetRoleFingerprintsParams) error {
	f.refreshed = append(f.refreshed, p.Ids...)
	return nil
}

func (f *fakeJobRenamer) InsertCompanySlugAlias(_ context.Context, p db.InsertCompanySlugAliasParams) (int64, error) {
	f.aliases = append(f.aliases, p)
	return 1, nil
}

func boardWrote(n int64) func(context.Context) (int64, error) {
	return func(context.Context) (int64, error) { return n, nil }
}

func TestRenameBoardJobsMovesJobsAndAliasesOnlyWhenAsked(t *testing.T) {
	r := BoardRename{Provider: "oracle", Board: "h.example/CX_1", OldName: "h.example/CX_1", Name: "Pella"}
	for _, alias := range []bool{false, true} {
		f := &fakeJobRenamer{movedFrom: []string{"h-example-cx-1", "b", "h-example-cx-1", "pella"}}
		r.AliasOldSlug = alias
		slug, old, err := RenameBoardJobs(context.Background(), f, r, boardWrote(1))
		if err != nil {
			t.Fatalf("alias=%t: %v", alias, err)
		}
		if slug != "pella" || f.gotJobs.NewSlug != "pella" || f.gotJobs.BoardPattern != externalid.BoardPattern(r.Board) || f.gotJobs.OldName != r.OldName {
			t.Fatalf("alias=%t: slug %q, jobs params %+v", alias, slug, f.gotJobs)
		}
		if want := []string{"b", "h-example-cx-1", "pella"}; !reflect.DeepEqual(old, want) {
			t.Fatalf("alias=%t: old slugs %v, want sorted distinct %v", alias, old, want)
		}
		if want := []int64{1, 2, 3, 4}; !slices.Equal(f.refreshed, want) {
			t.Errorf("alias=%t: role fingerprints of jobs %v written, want %v", alias, f.refreshed, want)
		}
		if got := len(f.aliases); (got == 1) != alias {
			t.Fatalf("alias=%t: %d alias row(s) written", alias, got)
		}
	}
}

// A board id that is the company's own name written together stays a spelling of it, so a source
// that writes it still reaches the company. Any other board id only redirects its old page.
func TestRenameBoardJobsAliasReason(t *testing.T) {
	for _, tc := range []struct{ board, name, want string }{
		{"pellawindows", "Pella Windows", "spelling"},
		{"acmeinc", "Acme, Inc.", "spelling"},
		{"pellawindows", "Marvin", "board_name"},
	} {
		f := &fakeJobRenamer{}
		r := BoardRename{Provider: "greenhouse", Board: tc.board, OldName: tc.board, Name: tc.name, AliasOldSlug: true}
		if _, _, err := RenameBoardJobs(context.Background(), f, r, boardWrote(1)); err != nil {
			t.Fatal(err)
		}
		if len(f.aliases) != 1 || f.aliases[0].Reason != tc.want {
			t.Errorf("%s named %s: aliases = %+v, want one with reason %s", tc.board, tc.name, f.aliases, tc.want)
		}
	}
}

func TestRenameBoardJobsUsesTheCanonicalSlug(t *testing.T) {
	f := &fakeJobRenamer{canonical: "pella-corporation"}
	slug, _, err := RenameBoardJobs(context.Background(), f, BoardRename{Provider: "oracle", Board: "h/x", OldName: "Old", Name: "Pella Private"}, boardWrote(1))
	if err != nil || slug != "pella-corporation" || f.gotJobs.NewSlug != "pella-corporation" {
		t.Fatalf("slug %q, jobs slug %q, err %v; want the alias registry's canonical slug", slug, f.gotJobs.NewSlug, err)
	}
	// The slug, not its fold: a retired slug answers for itself.
	if !slices.Equal(f.asked, []string{"pella-private"}) {
		t.Errorf("the registry was asked for %v, want pella-private", f.asked)
	}
}

func TestRenameBoardJobsFailsWhenTheBoardDidNotChange(t *testing.T) {
	f := &fakeJobRenamer{}
	if _, _, err := RenameBoardJobs(context.Background(), f, BoardRename{Provider: "oracle", Board: "h/x", OldName: "Old", Name: "New", AliasOldSlug: true}, boardWrote(0)); err == nil {
		t.Fatal("a board write of 0 rows succeeded; it must fail so the jobs half rolls back")
	}
	if len(f.aliases) != 0 {
		t.Fatal("an alias was written although the board write failed")
	}
}

func TestRenameBoardJobsReportsAJobsError(t *testing.T) {
	f := &fakeJobRenamer{jobsErr: errors.New("boom")}
	if _, _, err := RenameBoardJobs(context.Background(), f, BoardRename{Provider: "oracle", Board: "h/x", OldName: "Old", Name: "New"}, boardWrote(1)); err == nil {
		t.Fatal("a failed jobs move was not reported")
	}
}
