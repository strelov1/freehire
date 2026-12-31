package jobdedup

import (
	"context"
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/job/jobhash"
	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeFingerprints struct {
	batches  []int
	written  map[int64]string
	writeErr error
}

func (f *fakeFingerprints) ListRoleTexts(_ context.Context, ids []int64) ([]db.ListRoleTextsRow, error) {
	f.batches = append(f.batches, len(ids))
	var rows []db.ListRoleTextsRow
	for _, id := range ids {
		if id != 3 { // deleted meanwhile
			rows = append(rows, db.ListRoleTextsRow{ID: id, Title: "Welder", Description: "Welds pipes"})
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
	want := jobhash.RoleFingerprint(db.UpsertJobParams{CompanySlug: "acme", Title: "Welder", Description: "Welds pipes"})
	if len(f.written) != len(ids)-1 || f.written[1] != want || f.written[ids[len(ids)-1]] != want {
		t.Errorf("%d postings written, the first with %q; want %d with %q", len(f.written), f.written[1], len(ids)-1, want)
	}
	f.writeErr = errors.New("boom")
	if err := RefreshFingerprints(t.Context(), f, "acme", ids); !errors.Is(err, f.writeErr) {
		t.Errorf("err = %v, want the write's", err)
	}
}
