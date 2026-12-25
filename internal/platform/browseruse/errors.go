package browseruse

import (
	"errors"
	"fmt"
	"net/http"
)

// APIError is a non-2xx answer from the browser-use API. Its zero-value statuses are never
// produced: doJSON fills StatusCode, so callers can classify by it.
type APIError struct {
	StatusCode int
	// Op is the request that was refused, e.g. "POST /runs".
	Op   string
	Body string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("browseruse: %s: status %d: %s", e.Op, e.StatusCode, e.Body)
}

// IsUnavailable reports whether err is the provider refusing to serve ANY caller right now —
// an exhausted balance (402), rate limiting (429) or an outage (503) — rather than a verdict
// on the request itself. Nothing was created, so the caller owes no attempt and should ask
// again later.
func IsUnavailable(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	}
	return false
}
