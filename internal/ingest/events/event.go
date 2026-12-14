// Package events crawls tech events (hackathons, conferences, CTFs, programming contests)
// from public event platforms into the events table. It is a sibling of the job crawl, not
// part of it: an event has dates, a format and prizes rather than a company and an apply
// method, and it closes when it ends rather than when a liveness probe says so. Each source
// is one adapter returning []Event; Run upserts them, closes what ended or vanished and
// folds the same event listed by two sources.
package events

import (
	"context"
	"time"
)

// Kind is what sort of event it is; the values match events_kind_check.
const (
	KindHackathon   = "hackathon"
	KindConference  = "conference"
	KindCTF         = "ctf"
	KindContest     = "contest"
	KindCompetition = "competition"
)

// Format is how one attends; the values match events_format_check.
const (
	FormatOnline   = "online"
	FormatInPerson = "in_person"
	FormatHybrid   = "hybrid"
)

// Event is one listing as a source describes it, already mapped to freehire's vocabulary.
// Optional times are nil when the source does not say.
type Event struct {
	ExternalID         string
	Kind               string
	Title              string
	URL                string
	Summary            string
	Organizer          string
	ImageURL           string
	StartsAt           time.Time
	EndsAt             *time.Time
	Format             string
	Location           string
	City               string
	Country            string // lowercase ISO alpha-2, "" when unknown
	RegistrationEndsAt *time.Time
	CFPURL             string
	CFPEndsAt          *time.Time
	Prize              string
	PrizeUSD           *int64
	Themes             []string
	Participants       *int64
}

// Source is one event platform. Rank orders sources when the same event appears on two:
// the lower rank is kept as canonical, so a source with richer data (prizes, deadlines)
// ranks lower.
type Source interface {
	Provider() string
	Rank() int16
	Fetch(ctx context.Context) ([]Event, error)
}

// JSONGetter fetches a URL and decodes its JSON body.
type JSONGetter interface {
	GetJSON(ctx context.Context, url string, v any) error
}

// TextGetter fetches a URL and returns its raw body.
type TextGetter interface {
	GetText(ctx context.Context, url string) (string, error)
}

// Client is what the adapters need from the HTTP client; *sources.Client satisfies it.
type Client interface {
	JSONGetter
	TextGetter
}

// All builds every adapter over one client.
func All(c Client) []Source {
	return []Source{
		NewDevpost(c),
		NewMLH(c),
		NewDevfolio(c),
		NewConfsTech(c),
		NewDevelopersEvents(c),
		NewCTFtime(c),
		NewCodeforces(c),
	}
}
