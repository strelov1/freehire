package atsapply

import (
	"context"
	"errors"
	"testing"
	"time"
)

func readings(values ...int) (read func(context.Context) (int, error), calls *int) {
	calls = new(int)
	return func(context.Context) (int, error) {
		v := values[min(*calls, len(values)-1)]
		*calls++
		return v, nil
	}, calls
}

func TestSettle_WaitsForTheControlsToStopArriving(t *testing.T) {
	read, calls := readings(3, 3, 4, 5, 5)
	settle(context.Background(), read, time.Microsecond, 4)
	// Three reads of 3, 4 once, then 5 until it has repeated four times.
	if want := 4 + 4; *calls != want {
		t.Errorf("reads = %d, want %d", *calls, want)
	}
}

func TestSettle_GivesUpWhenTheDeadlinePasses(t *testing.T) {
	n := 0
	ever := func(context.Context) (int, error) { n++; return n, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	settle(ctx, ever, time.Millisecond, 3)
	if ctx.Err() == nil {
		t.Error("returned before the deadline although the form kept changing")
	}
}

func TestSettle_StopsOnAReadFailure(t *testing.T) {
	calls := 0
	settle(context.Background(), func(context.Context) (int, error) {
		calls++
		return 0, errors.New("gone")
	}, time.Microsecond, 3)
	if calls != 1 {
		t.Errorf("reads = %d, want 1", calls)
	}
}
