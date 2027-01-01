package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

const oracleSites = `{"hasMore": false, "items": [
	{"SiteNumber": "CX_1", "SiteCode": "CX", "StatusCode": "ORA_ACTIVE"},
	{"SiteNumber": "CX_9", "SiteCode": "OLD", "StatusCode": "ORA_INACTIVE"}]}`

func TestOracleCanonicalBoard(t *testing.T) {
	const host = "acme.fa.us2.oraclecloud.com"
	cases := []struct {
		name, board, want string
		http              *routedHTTP
		wantErr           bool
	}{
		{"listed active site", host + "/CX_1", host + "/CX_1", (&routedHTTP{}).route("recruitingCESites", oracleSites), false},
		{"case mismatch maps to listed spelling", host + "/cx_1", host + "/CX_1", (&routedHTTP{}).route("recruitingCESites", oracleSites), false},
		{"unlisted site refused", host + "/jobsearch", "", (&routedHTTP{}).route("recruitingCESites", oracleSites), true},
		{"inactive site refused", host + "/CX_9", "", (&routedHTTP{}).route("recruitingCESites", oracleSites), true},
		{"fetch failure does not block", host + "/jobsearch", host + "/jobsearch", (&routedHTTP{}).routeErr("recruitingCESites", errors.New("boom")), false},
		{"truncated list does not block", host + "/Z", host + "/Z",
			(&routedHTTP{}).route("recruitingCESites", `{"hasMore": true, "items": [{"SiteNumber": "CX_1", "StatusCode": "ORA_ACTIVE"}]}`), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := NewOracle(c.http).(BoardCanonicalizer).CanonicalBoard(context.Background(), c.board)
			if (err != nil) != c.wantErr || got != c.want {
				t.Errorf("CanonicalBoard(%q) = %q, %v; want %q, err=%v", c.board, got, err, c.want, c.wantErr)
			}
		})
	}
}

func TestOracleCanonicalBoardWithoutTransportDoesNotBlock(t *testing.T) {
	got, err := NewOracle(nil).(BoardCanonicalizer).CanonicalBoard(context.Background(), "a.fa.us2.oraclecloud.com/X")
	if err != nil || got != "a.fa.us2.oraclecloud.com/X" {
		t.Errorf("got %q, %v", got, err)
	}
}

// The id alone names a test environment, so it is refused without a transport too.
func TestOracleCanonicalBoardRefusesTestHosts(t *testing.T) {
	for host, test := range map[string]bool{
		"egue-dev12.fa.us6.oraclecloud.com":               true,
		"CBDT-Test.fa.us2.oraclecloud.com":                true,
		"fa-emfh-test-saasfaprod1.fa.ocs.oraclecloud.com": true,
		"rise-iambgs-dev1.fa.ocs.oraclecloud.com":         true,
		"fa-evmr-saasfaprod1.fa.ocs.oraclecloud.com":      false,
		"vmcfa-prod-iccgjb.fa.ocs.oraclecloud.com":        false,
		"city-devon-iabcde.fa.ocs.oraclecloud.com":        false,
		"test.fa.us2.oraclecloud.com":                     false,
	} {
		board := host + "/CX_1"
		got, err := NewOracle(nil).(BoardCanonicalizer).CanonicalBoard(context.Background(), board)
		if test && (err == nil || got != "") {
			t.Errorf("CanonicalBoard(%q) = %q, %v; want it refused", board, got, err)
		}
		if !test && (err != nil || got != board) {
			t.Errorf("CanonicalBoard(%q) = %q, %v; want it unchanged", board, got, err)
		}
	}
}

// oracleLists answers a listing, and a keyword search for one requisition, from the numbers each
// site lists; a site that is missing does not answer.
type oracleLists map[string][]int

func (l oracleLists) GetJSON(_ context.Context, u string, out any) error {
	u, err := url.QueryUnescape(u)
	if err != nil {
		return err
	}
	_, finder, _ := strings.Cut(u, "siteNumber=")
	site, rest, _ := strings.Cut(finder, ",")
	ids, ok := l[site]
	if !ok {
		return errors.New("no answer")
	}
	word, search := strings.CutPrefix(rest, `keyword="`)
	word, _, _ = strings.Cut(word, `"`)
	var list []string
	for _, n := range ids {
		// A keyword also finds a longer number that holds it, as a full-text search may.
		if id := fmt.Sprint(n); !search || strings.Contains(id, word) {
			list = append(list, fmt.Sprintf(`{"Id": %q}`, id))
		}
	}
	var limit, offset int
	_, part, _ := strings.Cut(rest, "limit=")
	if _, err := fmt.Sscanf(part, "%d,offset=%d", &limit, &offset); err != nil {
		return err
	}
	total := len(list)
	list = list[min(offset, total):min(offset+limit, total)]
	return json.Unmarshal(fmt.Appendf(nil, `{"items": [{"TotalJobsCount": %d, "requisitionList": [%s]}]}`, total, strings.Join(list, ",")), out)
}

func numbers(from, to int) []int {
	var out []int
	for n := from; n <= to; n++ {
		out = append(out, n)
	}
	return out
}

func TestOracleRepeatedOn(t *testing.T) {
	const host = "acme.fa.us2.oraclecloud.com/"
	lists := oracleLists{
		"CX_1":   numbers(1, 40),
		"CX_2":   numbers(101, 140),
		"SAME":   numbers(1, 40),
		"PART":   numbers(3, 25),
		"BOTH":   append(numbers(1, 20), numbers(101, 120)...),
		"OWN":    append(numbers(1, 3), 500),
		"1":      {1},
		"10":     {10},
		"NONE":   {},
		"BRAND":  numbers(1, 120),
		"PARENT": numbers(1, 3000),
	}
	cases := []struct {
		name, site string
		live, want []string
	}{
		{"the same list", "SAME", []string{host + "CX_2", host + "CX_1"}, []string{host + "CX_1"}},
		{"part of a longer list", "PART", []string{host + "CX_1"}, []string{host + "CX_1"}},
		{"split between two sites", "BOTH", []string{host + "CX_2", host + "CX_1"}, []string{host + "CX_1", host + "CX_2"}},
		{"a posting of its own", "OWN", []string{host + "CX_1", host + "CX_2"}, nil},
		{"only the newest postings are copies", "PARENT", []string{host + "BRAND"}, nil},
		{"only a longer number matches", "1", []string{host + "10"}, nil},
		{"another tenant's site", "SAME", []string{"other.fa.us2.oraclecloud.com/CX_1"}, nil},
		{"itself under another spelling", "SAME", []string{host + "same"}, nil},
		{"a live site that does not answer", "SAME", []string{host + "DOWN"}, nil},
		{"a candidate that does not answer", "DOWN", []string{host + "CX_1"}, nil},
		{"a candidate without postings", "NONE", []string{host + "CX_1"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NewOracle(lists).(BoardRepeater).RepeatedOn(context.Background(), host+c.site, c.live)
			if !slices.Equal(got, c.want) {
				t.Errorf("RepeatedOn(%s, %v) = %v, want %v", c.site, c.live, got, c.want)
			}
		})
	}
	if got := NewOracle(nil).(BoardRepeater).RepeatedOn(context.Background(), host+"SAME", []string{host + "CX_1"}); got != nil {
		t.Errorf("without a transport: %v, want nil", got)
	}
}
