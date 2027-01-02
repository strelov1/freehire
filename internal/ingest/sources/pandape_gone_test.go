package sources

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPandapeUnknownTenantIsBoardGone(t *testing.T) {
	f := &pdFake{pages: map[string]string{}}
	g := pandape{domain: pandapeBrazil, http: notFoundPoster{f}, limiter: noWait{}, maxNewPerBoard: 1}
	_, err := g.FetchNew(context.Background(), CompanyEntry{Board: "nosuchtenant"}, func(string) bool { return false })
	if !errors.Is(err, ErrBoardGone) {
		t.Fatalf("err = %v, want ErrBoardGone", err)
	}
}

// A renamed tenant's pager answers 404 like an unknown tenant's, while its vacancies stay open under
// the new label: read as gone, they would be closed. Only the front page's own 404 says "gone".
func TestPandapeListing404IsNotGoneWhileTheFrontPageAnswers(t *testing.T) {
	const site, renamed = "https://abstalents.pandape.infojobs.com.br/", "https://humni.pandape.infojobs.com.br/"
	for name, tc := range map[string]struct {
		front pdFront
		moved bool
	}{
		"renamed": {pdFront{final: renamed}, true},
		"served":  {pdFront{final: site}, false},
		"refused": {pdFront{err: &StatusError{Method: "GET", Code: 403, URL: site}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := pdAdapter(nil)
			g.http = tc.front
			_, err := g.Fetch(context.Background(), CompanyEntry{Board: "abstalents"})
			if err == nil || errors.Is(err, ErrBoardGone) {
				t.Errorf("err = %v, want a failure other than ErrBoardGone", err)
			}
			if moved := errors.Is(err, ErrBoardMoved); moved != tc.moved {
				t.Errorf("err = %v, ErrBoardMoved = %v, want %v", err, moved, tc.moved)
			}
			if tc.moved && !strings.Contains(err.Error(), renamed) {
				t.Errorf("err = %v, want it to name %s", err, renamed)
			}
		})
	}
}

// pdFront is a tenant whose pager answers 404 and whose front page answers final or err.
type pdFront struct {
	notFoundPoster
	final string
	err   error
}

func (f pdFront) GetHTMLResolved(context.Context, string) (*html.Node, string, error) {
	return nil, f.final, f.err
}

type notFoundPoster struct{ *pdFake }

func (notFoundPoster) PostFormJSON(_ context.Context, u string, _ url.Values, _ any) error {
	return &StatusError{Method: "POST", Code: 404, URL: u}
}
