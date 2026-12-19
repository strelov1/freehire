package handler

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/identity/auth"
)

// requireUserID returns the id the auth middleware stored on the request. The error
// branch is a defensive 401 for a handler wired without that middleware.
func requireUserID(c *fiber.Ctx) (int64, error) {
	id, ok := auth.UserID(c)
	if !ok {
		return 0, fiber.NewError(fiber.StatusUnauthorized, "unauthorized")
	}
	return id, nil
}

// requireUserIDFromContext is requireUserID for a contract handler (see contract.go).
func requireUserIDFromContext(ctx context.Context) (int64, error) {
	id, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return 0, fiber.NewError(fiber.StatusUnauthorized, "unauthorized")
	}
	return id, nil
}

// queryValues parses the raw query string into url.Values, preserving key case and
// repeated values (unlike Fiber's lowercasing accessors). A malformed query yields what
// ParseQuery salvaged, with one exception: an undecodable `limit` pair is kept in its
// raw form, so the page-limit reader refuses it with a 400 instead of silently serving
// the default page for a limit it never read.
func queryValues(c *fiber.Ctx) url.Values {
	raw := string(c.Request().URI().QueryString())
	vals, err := url.ParseQuery(raw)
	if err != nil {
		// The first raw `limit` pair decides, as it does for a repeated parameter
		// that parses: only when that pair is the undecodable one does recovery
		// keep it, in raw form, for the page-limit reader to refuse.
		for _, pair := range strings.Split(raw, "&") {
			key, value, _ := strings.Cut(pair, "=")
			if k, kerr := url.QueryUnescape(key); kerr != nil || k != "limit" {
				continue
			}
			if _, verr := url.QueryUnescape(value); verr != nil || strings.Contains(value, ";") {
				vals.Set("limit", value)
			}
			break
		}
	}
	return vals
}

// contractPathID is pathID for a contract operation, whose id param is declared a string so
// a value that is not a number keeps the "invalid id" answer.
func contractPathID(s string) (int64, error) {
	id, err := strconv.Atoi(s)
	if err != nil {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid id")
	}
	return int64(id), nil
}
