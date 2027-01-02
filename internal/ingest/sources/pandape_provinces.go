package sources

import (
	"context"
	"fmt"

	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
)

// pandapePastWindow is a listing that states more vacancies than the pager serves.
type pandapePastWindow int

func (n pandapePastWindow) Error() string {
	return fmt.Sprintf("pandape: the career site states %d vacancies, past the pager's %d-page window", int(n), pandapeMaxPages)
}

// listByProvince lists a tenant that states more vacancies than the pager serves, through the career
// site's own province filter. On 2027-01-02 the provinces of adeccoargentina named all 10,166 of its
// vacancies, those of manpowergroup 10,262 of 10,263 and those of talentfinder 12,081 of 12,083: the
// few left name no province. The largest province had 8,404.
func (s pandape) listByProvince(ctx context.Context, board string, total int) ([]pandapeCard, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	root, err := s.http.GetHTML(ctx, s.domain.site(board)+"/Vacancies")
	if err != nil {
		return nil, fmt.Errorf("pandape: the province filter of a listing of %d: %w", total, err)
	}
	var cards []pandapeCard
	ids := map[string]bool{}
	for _, province := range pandapeProvinces(root) {
		part, err := s.listPart(ctx, board, province)
		if err != nil {
			return nil, fmt.Errorf("province %s: %w", province, err)
		}
		for _, c := range part {
			if !ids[c.ID] { // a nationwide vacancy is in several provinces
				ids[c.ID] = true
				cards = append(cards, c)
			}
		}
	}
	// A vacancy that names no province is in no part, so one stored before its site outgrew the pager
	// closes as unseen. That loss is accepted: it was two vacancies of 12,083 at most, and the 500
	// unfiltered pages it would take to look for them need not reach them either.
	if total-len(cards) > total/100 {
		return nil, fmt.Errorf("pandape: the provinces name %d vacancies, the career site states %d", len(cards), total)
	}
	return cards, nil
}

var pandapeProvinceID = regexp.MustCompile(`^loc2_(\d+)$`)

// pandapeProvinces reads the filter's provinces from the career site's vacancy page: one checkbox
// each, <input id="loc2_26" value="26">.
func pandapeProvinces(root *xhtml.Node) []string {
	var out []string
	walk(root, func(n *xhtml.Node) bool {
		if n.Type == xhtml.ElementNode && n.Data == "input" {
			if m := pandapeProvinceID.FindStringSubmatch(Attr(n, "id")); m != nil {
				out = append(out, m[1])
			}
		}
		return true
	})
	return out
}
