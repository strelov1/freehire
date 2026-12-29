package linkimport

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/linksource"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// euCareersPage is a company's own careers page that embeds Lever's EU board.
type euCareersPage struct{}

func (euCareersPage) Resolve(context.Context, string) (string, string, string, bool) {
	return "lever", "acme", "https://jobs.eu.lever.co/acme", true
}

// The page's address names no residency, so the posting must be read from the region of the
// board behind it; the default region does not carry it.
func TestVanityLinkIsReadFromTheBoardsRegion(t *testing.T) {
	const raw = "https://careers.acme.example/jobs/11111111-1111-4111-8111-111111111111"
	im := &Importer{ingest: map[string]sources.Source{"lever": linkedInLeverSource{}}, boards: euCareersPage{}}

	t.Run("board found on the page", func(t *testing.T) {
		if _, ok := im.resolveVanityDomain(context.Background(), raw); !ok {
			t.Fatal("the posting was not read from the EU board")
		}
	})
	t.Run("employer named by the page", func(t *testing.T) {
		im := &Importer{
			reg:    []linksource.Source{linksource.NewGeneric(linkedInRedirectClient{final: raw})},
			ingest: im.ingest,
		}
		got, ok, err := im.Resolve(context.Background(), raw, Board{Source: "lever", Board: "acme", Region: "eu"})
		if err != nil || !ok || got.Source != "lever" || got.Job.Company != "Acme" {
			t.Fatalf("got %+v ok=%t err=%v, want the lever posting of Acme", got, ok, err)
		}
	})
	t.Run("board named by the caller", func(t *testing.T) {
		known := Board{Source: "lever", Board: "acme", Region: "eu"}
		if _, ok := im.resolveOnKnownBoard(context.Background(), raw, known); !ok {
			t.Fatal("the posting was not read from the EU board")
		}
	})
}
