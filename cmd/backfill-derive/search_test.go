package main

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConfigureSearch(t *testing.T) {
	pool := &pgxpool.Pool{}
	for _, tc := range []struct {
		flag                     string
		max                      int64
		titles, enabled, invalid bool
	}{
		{"", 0, false, false, false},
		{"0", 10001, true, false, false},
		{"1", 1, false, true, false},
		{"1", 10000, false, true, false},
		{"1", 0, false, false, true},
		{"1", 10001, false, false, true},
		{"1", 10, true, false, true},
		{"yes", 10, false, false, true},
	} {
		win := scanWindow{maxRows: tc.max, titlesOnly: tc.titles}
		err := win.configureSearch(tc.flag, pool)
		if (err != nil) != tc.invalid || (win.search == pool) != tc.enabled {
			t.Errorf("%+v: enabled=%v err=%v", tc, win.search != nil, err)
		}
	}
}
