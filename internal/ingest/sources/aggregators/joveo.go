package aggregators

import (
	"github.com/strelov1/freehire/internal/dict/classify"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// joveo adapts a Joveo publisher feed: one XML document per campaign, hosted on Joveo's S3
// bucket, listing every job the campaign currently pays for. Joveo attributes conversions
// entirely through each job's <url>, so that URL is the apply
// link and must reach the visitor byte for byte (outboundurl.TagFor leaves it untagged).
//
// The board is the feed URL itself; a campaign is one board row, so a second campaign is a
// second row and needs no code.
//
// The feed fans one posting out across dozens of US cities (each copy with its own reference
// number and tracking URL, the same title and the same description) although the work is
// remote. freehire shows the posting once: Fetch collapses the copies sharing a title and
// description into one job, keyed by that pair so the id survives the feed reshuffling its
// cities, and applies through the copy with the smallest reference number so the chosen URL
// is stable run to run.
type joveo struct {
	http kit.XMLGetter
}

// joveoLocation is where every Joveo campaign so far hires: remote, the US and Canada only.
// The feed's per-copy city is ad targeting, not a workplace, so it is not used.
const joveoLocation = "Remote - United States, Canada"

// NewJoveo builds the Joveo feed adapter over the given HTTP client.
func NewJoveo(c kit.XMLGetter) kit.Source { return joveo{http: c} }

func (joveo) Provider() string { return "joveo" }

// joveo lists jobs of the advertisers that buy the campaign, so it stays in the source facet.
func (joveo) Aggregator() {}

// FullCatalog: the feed is the campaign's whole job list, read in one request that fails
// rather than truncates (the shared client errors on a body past its cap), so a job missing
// from it has left the campaign.
func (joveo) FullCatalog() {}

// ValidateBoard holds a board to an https feed URL.
func (joveo) ValidateBoard(board string) error {
	u, err := url.Parse(strings.TrimSpace(board))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("joveo: board %q is not an https feed URL", board)
	}
	return nil
}

type joveoFeed struct {
	Jobs []joveoJob `xml:"job"`
}

type joveoJob struct {
	Date        string `xml:"date"`
	Company     string `xml:"company"`
	Advertiser  string `xml:"advertiser"`
	Reference   string `xml:"referencenumber"`
	Title       string `xml:"title"`
	Description string `xml:"description"`
	URL         string `xml:"url"`
	Category    string `xml:"category"`
}

// joveoCategories maps the feed's own <category> (the advertiser's product line, one per
// posting) into vocab.CategoryValues. It is the fallback for a title the classify dictionary
// cannot place ("Document Specialist", "HubSpot Consultant"): without a category a posting is
// withheld from search. The title still decides when it resolves, because it is the finer
// signal ("3D & CAD" holds both drafters and 3D artists). An unmapped value leaves the
// category to the pipeline.
var joveoCategories = map[string]string{
	"Finance & Accounting":         "finance",
	"Automation":                   "operations",
	"Video":                        "creative",
	"Productivity & Collaboration": "administration",
	"Website Builders":             "design",
	"Design & Graphics":            "design",
	"Customer Support":             "support",
	"E-commerce":                   "retail",
	"Development":                  "software_engineering",
	"Project Management":           "project_management",
	"Cloud Infrastructure":         "devops",
	"Data & Analytics":             "data_analytics",
	"3D & CAD":                     "creative",
	"CRM & Sales":                  "sales",
}

// category is the feed's category, used only when the title resolves none.
func (p joveoJob) category() string {
	if classify.Parse(p.Title).Category != "" {
		return ""
	}
	return joveoCategories[strings.TrimSpace(p.Category)]
}

// Fetch reads the whole feed. A feed left with no usable job (none listed, or every row missing
// its title, url or reference number) is an error rather than an
// empty catalogue: FullCatalog would otherwise let one bad response close every posting.
func (j joveo) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	if err := j.ValidateBoard(e.Board); err != nil {
		return nil, err
	}
	var feed joveoFeed
	if err := j.http.GetXML(ctx, strings.TrimSpace(e.Board), &feed); err != nil {
		return nil, fmt.Errorf("joveo: read feed: %w", err)
	}
	jobs := collapseJoveo(feed.Jobs)
	if len(jobs) == 0 {
		return nil, fmt.Errorf("joveo: feed lists no usable jobs (%d rows)", len(feed.Jobs))
	}
	return jobs, nil
}

// collapseJoveo turns the feed's per-city copies into one job per title and description.
func collapseJoveo(feed []joveoJob) []kit.Job {
	groups := map[string]joveoJob{}
	for _, p := range feed {
		p.Title = strings.TrimSpace(p.Title)
		p.URL = strings.TrimSpace(p.URL)
		p.Reference = strings.TrimSpace(p.Reference)
		if p.Title == "" || p.URL == "" || p.Reference == "" {
			continue
		}
		key := joveoGroupKey(p)
		if kept, ok := groups[key]; !ok || p.Reference < kept.Reference {
			groups[key] = p
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	jobs := make([]kit.Job, 0, len(keys))
	for _, k := range keys {
		jobs = append(jobs, groups[k].toJob(k))
	}
	return jobs
}

// joveoGroupKey is the stable id of a collapsed posting: a digest of the advertiser, title and
// description, which every city copy of one posting shares.
func joveoGroupKey(p joveoJob) string {
	sum := sha256.Sum256([]byte(p.employer() + "\x00" + p.Title + "\x00" + strings.TrimSpace(p.Description)))
	return hex.EncodeToString(sum[:12])
}

func (p joveoJob) employer() string {
	if c := strings.TrimSpace(p.Company); c != "" {
		return c
	}
	return strings.TrimSpace(p.Advertiser)
}

func (p joveoJob) toJob(id string) kit.Job {
	return kit.Job{
		ExternalID:  id,
		URL:         p.URL,
		Title:       p.Title,
		Company:     p.employer(),
		Location:    joveoLocation,
		Description: strings.TrimSpace(p.Description),
		Remote:      true,
		WorkMode:    "remote",
		Category:    p.category(),
		// Every posting is a per-task gig on the employer's marketplace (Workada):
		// paid per assignment, no hours, no tenure. The text says "contract", which
		// would file it beside months-long contractor roles.
		EmploymentType: "freelance",
		// "2026-12-03 17:35:43.000 UTC"
		PostedAt: kit.ParseLayout("2006-01-02 15:04:05.000 MST", strings.TrimSpace(p.Date)),
	}
}
