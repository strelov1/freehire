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

// maxTitlesQueryLen bounds the titles as the profile alert stores them, inside its URL-encoded
// saved query (title:"A" OR title:"B"), which must stay under the saved-search bound of 4000
// beside the other profile lists' budgets (web/src/lib/profileFilters.ts). A percent escape
// makes Cyrillic text six times longer and CJK nine, so five long Latin titles fit and five
// long Cyrillic ones do not. Mirrored by MAX_TITLES_QUERY_LENGTH in web/src/lib/profileLimits.ts.
const maxTitlesQueryLen = 800

var (
	// ErrTooManyTitles is a title list past MaxTitles once duplicates are dropped (400).
	ErrTooManyTitles = errors.New("userprofile: too many titles")
	// ErrInvalidTitle is a title longer than maxTitleLen (mapped to 400).
	ErrInvalidTitle = errors.New("userprofile: title is too long")
	// ErrTitlesTooLong is a title list past maxTitlesQueryLen as a whole (mapped to 400).
	ErrTitlesTooLong = errors.New("userprofile: titles are too long together")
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
	if titlesQueryLen(out) > maxTitlesQueryLen {
		return nil, ErrTitlesTooLong
	}
	return out, nil
}

// QueryLen is a ceiling on the characters s takes in a URL-encoded query, byte by byte (see
// escapedLen). The profile alert's query must stay within the saved-search bound (4000), so
// the feed's per-list budgets and the titles' own bound both count in it. Mirrored by
// queryLength in web/src/lib/profileFilters.ts.
func QueryLen(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n += escapedLen(s[i])
	}
	return n
}

// escapedLen is what byte b takes in a URL-encoded query: itself for a Latin letter, a
// digit, a space (sent as +), '-', '.' or '_', a %XX escape for anything else.
func escapedLen(b byte) int {
	switch {
	case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9', b == ' ', b == '-', b == '.', b == '_':
		return 1
	}
	return 3
}

// titlesQueryLen is a ceiling on the characters titles add to the alert's encoded query:
// each title's QueryLen, its title:"…" wrapper (14) and the OR joining it to the one before
// (4). Mirrored by titlesQueryLength in web/src/lib/profileTitles.ts.
func titlesQueryLen(titles []string) int {
	n := 0
	for i, t := range titles {
		n += 14 + QueryLen(t)
		if i > 0 {
			n += 4
		}
	}
	return n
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
