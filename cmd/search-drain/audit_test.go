package main

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

func TestAuditSearchDB(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	updated := now.Add(-time.Second)
	stale := updated.Add(-time.Second)
	listed := db.Job{
		ID:          1,
		Description: "Build software",
		UpdatedAt:   pgtype.Timestamptz{Time: updated.Add(900 * time.Millisecond), Valid: true},
	}
	private := listed
	private.IsPrivate = true
	withheld := listed
	withheld.Description = ""
	closed := listed
	closed.ClosedAt = pgtype.Timestamptz{Time: now, Valid: true}
	duplicate := listed
	duplicate.DuplicateOf = pgtype.Int8{Int64: 2, Valid: true}
	both := duplicate
	both.ClosedAt = closed.ClosedAt

	missing := auditSearchDBDocument{}
	current := auditSearchDBDocument{ID: 1, UpdatedAt: &updated}
	old := auditSearchDBDocument{ID: 1, UpdatedAt: &stale}
	closedDoc := auditSearchDBDocument{ID: 1, IsClosed: true}
	duplicateDoc := auditSearchDBDocument{ID: 1, IsDuplicate: true}
	bothDoc := auditSearchDBDocument{ID: 1, IsClosed: true, IsDuplicate: true}
	for _, tc := range []struct {
		name   string
		job    db.Job
		doc    auditSearchDBDocument
		repair bool
	}{
		{"whole-second match", listed, current, false},
		{"stale listed", listed, old, true},
		{"missing timestamp", listed, auditSearchDBDocument{ID: 1}, true},
		{"missing listed", listed, missing, true},
		{"hidden listed", listed, closedDoc, true},
		{"listed marked duplicate", listed, duplicateDoc, true},
		{"missing deleted", db.Job{}, missing, false},
		{"retained deleted", db.Job{}, closedDoc, true},
		{"missing private", private, missing, false},
		{"retained private", private, closedDoc, true},
		{"missing withheld", withheld, missing, false},
		{"visible withheld", withheld, current, true},
		{"hidden withheld", withheld, closedDoc, false},
		{"missing closed", closed, missing, false},
		{"visible closed", closed, current, true},
		{"closed marker", closed, closedDoc, false},
		{"closed with existing duplicate marker", closed, bothDoc, false},
		{"missing duplicate", duplicate, missing, false},
		{"visible duplicate", duplicate, current, true},
		{"duplicate marker", duplicate, duplicateDoc, false},
		{"duplicate with existing closed marker", duplicate, bothDoc, false},
		{"missing second marker", both, closedDoc, true},
		{"both markers", both, bothDoc, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := searchDBAuditNeedsRepair(tc.job, tc.doc, now); got != tc.repair {
				t.Fatalf("repair = %t, want %t", got, tc.repair)
			}
		})
	}
}
