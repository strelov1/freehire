package atsapply

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// A form is server-rendered and then taken over by the platform's script, which adds
// controls a moment after the form is visible: Greenhouse draws its consent boxes there,
// about 0.1 s later on a loaded host. A scan taken at once misses them.
const (
	formSettlePoll = 100 * time.Millisecond
	// formSettleReads is how many reads in a row must repeat the count before them: a second
	// of no change.
	formSettleReads = 10
	// formCaptureTimeout bounds the settling and the capture together. It is its own clock,
	// never taken from the wait for the form (pageLoadTimeout).
	formCaptureTimeout = 8 * time.Second
	formSettleTimeout  = 5 * time.Second
)

// captureSettledForm waits for the form's controls to stop arriving and returns the page.
func captureSettledForm(ctx context.Context, formID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, formCaptureTimeout)
	defer cancel()

	settleCtx, settleCancel := context.WithTimeout(ctx, formSettleTimeout)
	defer settleCancel()
	count := fmt.Sprintf(`document.getElementById(%q).querySelectorAll('input,select,textarea').length`, formID)
	settle(settleCtx, func(ctx context.Context) (int, error) {
		return chromedp.Run(ctx, chromedp.Evaluate[int](count))
	}, formSettlePoll, formSettleReads)

	return chromedp.Run(ctx, chromedp.OuterHTML("html"))
}

// settle reads until the value has repeated stableReads times in a row, the context ends or
// a read fails. It only waits: whatever is on the page then is what gets scanned.
func settle(ctx context.Context, read func(context.Context) (int, error), poll time.Duration, stableReads int) {
	last, repeated := -1, 0 // no count is negative, so the first read is never a repeat
	for repeated < stableReads {
		n, err := read(ctx)
		if err != nil {
			return
		}
		if n == last {
			repeated++
		} else {
			last, repeated = n, 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(poll):
		}
	}
}
