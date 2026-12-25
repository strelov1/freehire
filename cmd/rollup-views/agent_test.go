package main

import (
	"testing"
	"time"
)

func TestAgentRowsAreOrderedByJobThenDay(t *testing.T) {
	d1 := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	rows := buildAgentRows(map[time.Time]map[int64]int{
		d2: {9: 1, 3: 2},
		d1: {9: 4},
	})
	want := []struct {
		id  int64
		day time.Time
	}{{3, d2}, {9, d1}, {9, d2}}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, w := range want {
		if rows[i].jobID != w.id || !rows[i].day.Time.Equal(w.day) {
			t.Errorf("rows[%d] = %d/%v, want %d/%v", i, rows[i].jobID, rows[i].day.Time, w.id, w.day)
		}
	}
}
