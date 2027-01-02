package boardcatalog

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/json"
)

type sitesGetter struct{}

func (sitesGetter) GetJSON(_ context.Context, _ string, out any) error {
	return json.Unmarshal([]byte(`{"hasMore":false,"items":[{"SiteNumber":"CX_1","StatusCode":"ORA_ACTIVE"}]}`), out)
}

// recordRepo echoes what Insert hands it, so a test sees the canonical board and the status.
type recordRepo struct{ fakeRepo }

func (recordRepo) InsertRow(_ context.Context, in InsertInput, st Status, reason string) (Board, error) {
	return Board{Board: in.Board, Company: in.Company, Status: st, RejectedReason: reason}, nil
}

// The board's postings are stored with the codes decoded, and a rename finds them by this name.
func TestInsertDecodesHTMLCodesInTheCompany(t *testing.T) {
	in := InsertInput{Provider: "greenhouse", Company: "Cousin &amp; Co. Inc", Board: "cousinco"}
	b, err := NewInserter(&recordRepo{}, sources.Taxonomy()).Insert(context.Background(), in, StatusActive)
	if err != nil || b.Status != StatusActive || b.Company != "Cousin & Co. Inc" {
		t.Errorf("Insert = %+v, %v; want the company as Cousin & Co. Inc", b, err)
	}
}

func TestInsertCanonicalisesAndRefusesOracleSite(t *testing.T) {
	reg := map[string]sources.Source{"oracle": sources.NewOracle(sitesGetter{})}
	ins := NewInserter(&recordRepo{}, reg)
	in := InsertInput{Provider: "oracle", Company: "Acme", Board: "a.fa.us2.oraclecloud.com/cx_1"}

	b, err := ins.Insert(context.Background(), in, StatusPending)
	if err != nil || b.Status != StatusPending || b.Board != "a.fa.us2.oraclecloud.com/CX_1" {
		t.Errorf("listed site: %+v, %v", b, err)
	}
	in.Board = "a.fa.us2.oraclecloud.com/jobsearch"
	b, err = ins.Insert(context.Background(), in, StatusPending)
	if err != nil || b.Status != StatusRejected || b.RejectedReason == "" {
		t.Errorf("unlisted site: %+v, %v", b, err)
	}
}

// repeating is an adapter whose boards all list what the live ones list.
type repeating struct{ sources.Source }

func (repeating) RepeatedOn(_ context.Context, _ string, live []string) []string { return live }

// Two sites of one tenant come in one harvest; the second lists nothing new once the first is in.
func TestInsertRefusesABoardThatRepeatsLiveOnes(t *testing.T) {
	reg := map[string]sources.Source{"greenhouse": repeating{sources.Taxonomy()["greenhouse"]}}
	ins := NewInserter(&recordRepo{}, reg)
	in := InsertInput{Provider: "greenhouse", Company: "Acme", Board: "acme"}

	if b, err := ins.Insert(context.Background(), in, StatusPending); err != nil || b.Status != StatusPending {
		t.Fatalf("first board: %+v, %v", b, err)
	}
	in.Board = "acmecareers"
	b, err := ins.Insert(context.Background(), in, StatusPending)
	if !errors.Is(err, ErrRepeatedBoard) || !strings.HasSuffix(err.Error(), ": acme") || b.Board != "" {
		t.Errorf("repeating board: %+v, %v; want ErrRepeatedBoard naming acme", b, err)
	}
}
