package pipeline

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
)

// deadlineAwareStore refuses a write on an ended context, the way the database driver does.
type deadlineAwareStore struct{ *fakeStore }

func (s deadlineAwareStore) Save(ctx context.Context, j job.Job) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.fakeStore.Save(ctx, j)
}

// A board whose fetch the deadline catches returns what it read, and until 2026-11 every one of
// those postings then failed to save on the same ended context: Lowe's, Costco and Domino's
// boards (10k-25k postings) saved nothing run after run, and each run started them from zero.
// WriteReserve ends the fetches that much ahead of the run's deadline, so what a cut board read
// is written, and the next run starts past it. The board is still cut short, so it must stay
// interrupted and out of the board-scoped close.
func TestRunWritesWhatACutBoardReadWithinTheWriteReserve(t *testing.T) {
	store := deadlineAwareStore{&fakeStore{}}
	r := Runner{Registry: registry(deadlineSource{provider: "workday"}), Store: store, WriteReserve: 300 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	stats, err := r.Run(ctx, []sources.CompanyEntry{
		{Company: "Fast Co", Provider: "workday", Board: "fast"},
		{Company: "Slow Co", Provider: "workday", Board: "slow"},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run error = %v, want one wrapping the deadline: the run did not finish every board", err)
	}
	if got := len(store.saved); got != 2 {
		t.Fatalf("saved %d postings, want 2: the cut board's read must be written", got)
	}
	got := stats["workday"]
	if got.Interrupted != 1 || got.Failed != 0 || got.Skipped != 0 {
		t.Errorf("Interrupted = %d, Failed = %d, Skipped = %d; want 1, 0, 0", got.Interrupted, got.Failed, got.Skipped)
	}
	if names := boardNames(got.QualifyingBoards); !slices.Equal(names, []string{"fast"}) {
		t.Errorf("QualifyingBoards = %v, want only the board finished in time", names)
	}
}

// windowedStream reads its board whole at once and publishes the context it was given.
type windowedStream struct {
	deadlineSource
	fetchCtx chan context.Context
}

func (s windowedStream) FetchStream(ctx context.Context, e sources.CompanyEntry, emit func(sources.Job)) error {
	s.fetchCtx <- ctx
	emit(sources.Job{ExternalID: "1", Title: "Backend Engineer", Company: e.Company})
	return nil
}

// reserveStore saves only once the stream's fetch window has closed.
type reserveStore struct {
	deadlineAwareStore
	fetchCtx chan context.Context
}

func (s reserveStore) Save(ctx context.Context, j job.Job) error {
	<-(<-s.fetchCtx).Done()
	return s.deadlineAwareStore.Save(ctx, j)
}

// A stream read to its end is whole however long its last writes take: the reserve is there for
// them. Read as cut short, it made the run report itself truncated and skip its source-wide close.
func TestRunKeepsAStreamWholeWhoseLastWritesUseTheReserve(t *testing.T) {
	fetchCtx := make(chan context.Context, 1)
	store := reserveStore{deadlineAwareStore{&fakeStore{}}, fetchCtx}
	src := windowedStream{deadlineSource{provider: "taleo"}, fetchCtx}
	r := Runner{Registry: registry(src), Store: store, WriteReserve: 5 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second+300*time.Millisecond)
	defer cancel()

	stats, err := r.Run(ctx, []sources.CompanyEntry{{Company: "Acme", Provider: "taleo", Board: "acme"}})
	if err != nil {
		t.Errorf("Run error = %v, want none: the run read and saved everything", err)
	}
	got := stats["taleo"]
	if got.Ingested != 1 || got.Interrupted != 0 {
		t.Errorf("Ingested = %d, Interrupted = %d; want 1, 0", got.Ingested, got.Interrupted)
	}
	if names := boardNames(got.QualifyingBoards); !slices.Equal(names, []string{"acme"}) {
		t.Errorf("QualifyingBoards = %v, want the board that was read whole", names)
	}
}

// emptyHandedStream ends without a posting, on the error fail returns.
type emptyHandedStream struct {
	deadlineSource
	fail func(context.Context) error
}

func (s emptyHandedStream) FetchStream(ctx context.Context, _ sources.CompanyEntry, _ func(sources.Job)) error {
	return s.fail(ctx)
}

// A stream that ends empty-handed is the board's failure, unless the run ended it: the fetch
// window closes while the run's own context is still live, so that context does not say it.
func TestRunRecordsAnEmptyHandedStreamUnlessTheRunEndedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		fail                      func(context.Context) error
		wantFailures, interrupted int
	}{
		"the fetch window closed": {func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}, 0, 1},
		"a limiter refused ahead of it": {func(ctx context.Context) error {
			_, err := limiterRefusedSource{}.Fetch(ctx, sources.CompanyEntry{})
			return err
		}, 0, 1},
		"the board is down": {func(context.Context) error { return errors.New("503") }, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			health := &fakeHealth{}
			src := emptyHandedStream{deadlineSource{provider: "taleo"}, tc.fail}
			r := Runner{Registry: registry(src), Store: &fakeStore{}, BoardHealth: health, WriteReserve: 5 * time.Second}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second+200*time.Millisecond)
			defer cancel()

			stats, _ := r.Run(ctx, []sources.CompanyEntry{{Company: "Acme", Provider: "taleo", Board: "acme"}})
			if got := len(health.failures); got != tc.wantFailures {
				t.Errorf("recorded %d failures, want %d", got, tc.wantFailures)
			}
			if len(health.successes) != 0 {
				t.Errorf("successes = %v, want none for a stream that read nothing", health.successes)
			}
			if got := stats["taleo"].Interrupted; got != tc.interrupted {
				t.Errorf("Interrupted = %d, want %d", got, tc.interrupted)
			}
		})
	}
}

// deadlineStreamSource emits one posting, then reads on until its context ends unless the board
// is "fast".
type deadlineStreamSource struct{ deadlineSource }

func (s deadlineStreamSource) FetchStream(ctx context.Context, e sources.CompanyEntry, emit func(sources.Job)) error {
	emit(sources.Job{ExternalID: "1", Title: "Backend Engineer", Company: e.Company})
	if e.Board == "fast" {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

// A stream writes in batches, so the postings of its last one are still in memory when the
// deadline cuts it. They must be written like a buffered board's.
func TestRunWritesTheLastBatchOfACutStreamWithinTheWriteReserve(t *testing.T) {
	store := deadlineAwareStore{&fakeStore{}}
	src := deadlineStreamSource{deadlineSource{provider: "taleo"}}
	r := Runner{Registry: registry(src), Store: store, WriteReserve: 300 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	stats, err := r.Run(ctx, []sources.CompanyEntry{
		{Company: "Fast Co", Provider: "taleo", Board: "fast"},
		{Company: "Slow Co", Provider: "taleo", Board: "slow"},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run error = %v, want one wrapping the deadline: the run did not finish every board", err)
	}
	if got := len(store.saved); got != 2 {
		t.Fatalf("saved %d postings, want 2: the cut stream's last batch must be written", got)
	}
	got := stats["taleo"]
	if got.Interrupted != 1 || got.Skipped != 0 {
		t.Errorf("Interrupted = %d, Skipped = %d; want 1, 0", got.Interrupted, got.Skipped)
	}
	if names := boardNames(got.QualifyingBoards); !slices.Equal(names, []string{"fast"}) {
		t.Errorf("QualifyingBoards = %v, want only the board finished in time", names)
	}
}
