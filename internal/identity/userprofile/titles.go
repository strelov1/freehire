package userprofile

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxTitles caps the exact job titles one profile follows. The feed and the profile alert
// join them into one OR'd title search, and the search takes at most five alternatives
// (search.ParseQuery). The migration's cardinality CHECK is the backstop.
const MaxTitles = 5

// maxTitleLen bounds one title. Real titles run well under it; it keeps five of them, quoted
// into the profile alert's saved query, clear of that query's length bound.
const maxTitleLen = 100

var (
	// ErrTooManyTitles is a title list past MaxTitles once duplicates are dropped (400).
	ErrTooManyTitles = errors.New("userprofile: too many titles")
	// ErrInvalidTitle is a title longer than maxTitleLen (mapped to 400).
	ErrInvalidTitle = errors.New("userprofile: title is too long")
)

// NormalizeTitles readies a replacement title list: each title has its double quotes (the
// title search's own syntax) and repeated whitespace folded to single spaces, blanks are
// dropped, and a title repeating an earlier one in any letter case is dropped, the first
// spelling kept. Never nil, so an empty list clears the stored one.
func NormalizeTitles(titles []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range titles {
		t := strings.Join(strings.Fields(strings.ReplaceAll(raw, `"`, " ")), " ")
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxTitleLen {
			return nil, ErrInvalidTitle
		}
		if key := strings.ToLower(t); !seen[key] {
			seen[key] = true
			out = append(out, t)
		}
	}
	if len(out) > MaxTitles {
		return nil, ErrTooManyTitles
	}
	return out, nil
}

// SetTitles replaces the exact job titles the caller follows, creating a minimal profile when
// there is none. Saved titles narrow the feed and the profile alert to postings with those
// titles (see feed.ProfileQuery); an empty list clears them.
func (s *Service) SetTitles(ctx context.Context, userID int64, titles []string) (Profile, error) {
	normalized, err := NormalizeTitles(titles)
	if err != nil {
		return Profile{}, err
	}
	return s.repo.SetTitles(ctx, userID, normalized)
}
