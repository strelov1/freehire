package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/strelov1/freehire/internal/search/search"
)

// Keep both sets of credentials in place so rolling back reads needs only
// a flag change and an API restart. Indexing workers have their own settings.
func apiSearchClient(ctx context.Context, rdb *redis.Client, meiliURL, meiliKey string) (*search.Client, error) {
	if search.SearchDBEnabled() {
		endpoint := os.Getenv("FREEHIRE_SEARCHDB_URL")
		key := os.Getenv("FREEHIRE_SEARCHDB_KEY")
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("FREEHIRE_SEARCHDB_URL must be an HTTP(S) endpoint without credentials, query or fragment")
		}
		if strings.TrimSpace(key) == "" {
			return nil, errors.New("FREEHIRE_SEARCHDB_KEY is required for SearchDB reads")
		}
		// Keep grouped counts and filter-only queries on the same catalogue.
		return search.NewClient(strings.TrimRight(endpoint, "/"), key), nil
	}
	if meiliKey == "" {
		return nil, nil
	}
	opts, err := facetEngineOptions(ctx, rdb)
	if err != nil {
		return nil, err
	}
	return search.NewClient(meiliURL, meiliKey, opts...), nil
}
