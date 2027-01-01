package jobdedup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/job/jobhash"
	"github.com/strelov1/freehire/internal/platform/db"
)

func roleTitle(id int64) string { return fmt.Sprint("Welder ", id) }

type fakeFingerprints struct {
	batches  []int
	written  map[int64]string
	writeErr error
}

func (f *fakeFingerprints) ListRoleTexts(_ context.Context, ids []int64) ([]db.ListRoleTextsRow, error) {
	f.batches = append(f.batches, len(ids))
	var rows []db.ListRoleTextsRow
	for _, id := range slices.Backward(ids) { // in no order the ids promise
		if id != 3 { // deleted meanwhile
			rows = append(rows, db.ListRoleTextsRow{ID: id, Title: roleTitle(id), Description: "Welds pipes"})
		}
	}
	return rows, nil
}

func (f *fakeFingerprints) SetRoleFingerprints(_ context.Context, p db.SetRoleFingerprintsParams) error {
	for i, id := range p.Ids {
		f.written[id] = p.Fingerprints[i]
	}
	return f.writeErr
}

func TestRefreshFingerprints(t *testing.T) {
	ids := make([]int64, 2*fingerprintBatch+1)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	f := &fakeFingerprints{written: map[int64]string{}}
	if err := RefreshFingerprints(t.Context(), f, "acme", ids); err != nil {
		t.Fatal(err)
	}
	if len(f.batches) != 3 || f.batches[0] != fingerprintBatch || f.batches[2] != 1 {
		t.Errorf("batches = %v, want %d, %d and 1", f.batches, fingerprintBatch, fingerprintBatch)
	}
	if len(f.written) != len(ids)-1 {
		t.Errorf("%d postings written, want all but the deleted one, %d", len(f.written), len(ids)-1)
	}
	for id, got := range f.written {
		if want := jobhash.RoleFingerprint(db.UpsertJobParams{CompanySlug: "acme", Title: roleTitle(id), Description: "Welds pipes"}); got != want {
			t.Fatalf("posting %d has the fingerprint %q, want its own, %q", id, got, want)
		}
	}
	f.writeErr = errors.New("boom")
	if err := RefreshFingerprints(t.Context(), f, "acme", ids); !errors.Is(err, f.writeErr) {
		t.Errorf("err = %v, want the write's", err)
	}
}
