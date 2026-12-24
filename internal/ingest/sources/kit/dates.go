package kit

import "time"

// maxPostedAtSkew is how far past "now" a posted_at may sit before NotFuture treats it as
// bogus rather than clock skew or a timezone-ahead date-only value (a UTC+14 "today" parses
// to a UTC instant a few hours ahead). Comfortably larger than any real skew, far smaller
// than the month-scale errors a misread deadline/validThrough or wrong year produces.
const maxPostedAtSkew = 48 * time.Hour

// NotFuture drops a posted_at that lies meaningfully in the future: a posting cannot be
// published after now, so such a value is a source or parse artifact (a deadline misread as
// the publish date, a wrong year) that would otherwise sort the job to the very top of the
// "freshest first" browse. It returns nil — the job reads as undated rather than freshest —
// instead of clamping to now, so a bogus date can't masquerade as fresh. A nil or in-range
// time passes through unchanged. Every adapter's date parser funnels through it.
func NotFuture(t *time.Time) *time.Time {
	if t != nil && t.After(time.Now().Add(maxPostedAtSkew)) {
		return nil
	}
	return t
}

// ParseLayout parses a platform timestamp with the given layout into a posted_at,
// returning nil on an empty or unparseable value (posted_at is nullable — a missing or
// malformed date is not an error).
func ParseLayout(layout, s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return nil
	}
	return NotFuture(&t)
}

// ParseRFC3339 parses an RFC3339 timestamp (the common ATS format). RFC3339Nano
// accepts both fractional and plain-second forms (Z and colon offsets), a strict
// superset of RFC3339. As a fallback it accepts the RFC822-style numeric offset
// WITHOUT a colon (e.g. iCIMS careers-home's "2026-06-30T15:42:00+0000"), which
// RFC3339 rejects — the fallback layout only matches numeric offsets, so a Z or
// colon-offset string that reached here (parse or NotFuture failure) still yields nil.
func ParseRFC3339(s string) *time.Time {
	if t := ParseLayout(time.RFC3339Nano, s); t != nil {
		return t
	}
	return ParseLayout("2006-01-02T15:04:05.999999999-0700", s)
}

// ParseRFC3339OrDate parses a JobPosting datePosted that a board may emit as either a full
// RFC3339 timestamp or a bare "2006-01-02" date, trying the timestamp first. Shared by the
// ld+json adapters whose datePosted format varies by tenant (briefhq, northstone).
func ParseRFC3339OrDate(s string) *time.Time {
	if t := ParseRFC3339(s); t != nil {
		return t
	}
	return ParseDate(s)
}

// ParseDate parses a date-only timestamp ("2006-01-02", as Workable emits).
func ParseDate(s string) *time.Time { return ParseLayout("2006-01-02", s) }

// ParseSpaceTime parses a space-separated, zone-named timestamp ("2006-01-02 15:04:05
// MST", as Recruitee emits). Recruitee emits UTC; an unrecognized zone abbreviation
// would be read as offset 0, acceptable for an approximate posted_at.
func ParseSpaceTime(s string) *time.Time { return ParseLayout("2006-01-02 15:04:05 MST", s) }

// ParsePubDate parses an RSS <pubDate>, an RFC1123 timestamp with a numeric offset, a zone name,
// or the bare "Z" .NET's feed writer uses for UTC, which time.RFC1123 does not accept. Shared by
// the RSS-feed adapters (trakstar, earcu, likeit, pageup).
func ParsePubDate(s string) *time.Time {
	if t := ParseLayout(time.RFC1123Z, s); t != nil {
		return t
	}
	if t := ParseLayout("Mon, 02 Jan 2006 15:04:05 Z", s); t != nil {
		return t
	}
	return ParseLayout(time.RFC1123, s)
}

// ParseEpochMillis converts a Unix-millisecond timestamp into a posted_at, returning
// nil for a zero value (treated as "no date").
func ParseEpochMillis(ms int64) *time.Time {
	if ms == 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return NotFuture(&t)
}

// ParseEpochSeconds converts a Unix-second timestamp into a posted_at, returning nil for
// a zero value (treated as "no date"). Gem dates postings with firstPublishedTsSec.
func ParseEpochSeconds(s int64) *time.Time {
	if s == 0 {
		return nil
	}
	t := time.Unix(s, 0).UTC()
	return NotFuture(&t)
}
