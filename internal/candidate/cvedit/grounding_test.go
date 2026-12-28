package cvedit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/candidate/cv"
)

// citedBank answers every id with the evidence registered under it.
type citedBank map[string]Evidence

func (b citedBank) Publishable(_ context.Context, _ int64, id string) (Evidence, error) {
	ev, ok := b[id]
	if !ok {
		return Evidence{}, errors.New("no banked achievement with that id")
	}
	return ev, nil
}

// groundingEdit runs one agent batch against the sample CV (Engineer at Acme, Junior at
// Initech, skills Go and SQL) and reports the error and whether anything was written.
func groundingEdit(t *testing.T, ev Evidence, ops ...Op) (*fakeRepo, error) {
	t.Helper()
	repo := newFakeRepo()
	e, _ := newEditor(repo, citedBank{"ev": ev})
	for i := range ops {
		if ops[i].EvidenceID == "" {
			ops[i].EvidenceID = "ev"
		}
	}
	return repo, agentEdit(t, e, ops...)
}

func requireUngrounded(t *testing.T, err error, repo *fakeRepo, mentions ...string) {
	t.Helper()
	if !errors.Is(err, ErrUngrounded) {
		t.Fatalf("got %v, want ErrUngrounded", err)
	}
	for _, m := range mentions {
		if !strings.Contains(err.Error(), m) {
			t.Errorf("refusal %q does not name %q", err, m)
		}
	}
	if repo.saves != 0 || len(repo.revisions) != 0 {
		t.Fatal("a refused edit wrote something")
	}
}

func TestGroundingRefusesANumberNeitherTheCVNorTheEvidenceStates(t *testing.T) {
	ev := Evidence{Text: "Validated reconciliation across 120+ APIs"}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Validated reconciliation across 500+ APIs, cutting defects by 40%"})
	requireUngrounded(t, err, repo, `"500"`, `"40"`)

	if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Reconciled responses across more than 120 APIs"}); err != nil {
		t.Fatalf("a rephrasing of the evidence's own figure was refused: %v", err)
	}
}

func TestGroundingRefusesATechnologyOrNameFromNowhere(t *testing.T) {
	ev := Evidence{Text: "Automated the regression suite"}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Automated the regression suite with Playwright on Azure"})
	requireUngrounded(t, err, repo, "Playwright", "Azure")

	// Lowercase does not hide a technology: the skill dictionary still recognises it.
	repo, err = groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "skills[0].items[0]"), Value: "kubernetes"})
	requireUngrounded(t, err, repo, "kubernetes")
}

// The dictionary files both risks under one skill, which finds jobs and proves nothing on a CV.
func TestGroundingRefusesAnotherKindOfTheSameCraft(t *testing.T) {
	ev := Evidence{Text: "Reported market risk to the board, ran KYC reviews and sanctions screening, " +
		"reconciled SWIFT messages under Sarbanes-Oxley"}
	for _, chip := range []string{"Operational risk", "Operational risk 2024", "Anti-Money Laundering", "Enhanced due diligence", "payment-systems"} {
		repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "skills[0].items[0]"), Value: chip})
		requireUngrounded(t, err, repo, chip)
	}

	for _, chip := range []string{"Market risk", "Know Your Customer", "SWIFT", "SOX"} {
		if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "skills[0].items[0]"), Value: chip}); err != nil {
			t.Errorf("%q was refused: %v", chip, err)
		}
	}
}

// "M&A" is one name for what the evidence writes in full, not two stray letters.
func TestGroundingReadsAnInitialismWhole(t *testing.T) {
	ev := Evidence{Text: "Led mergers and acquisitions for the group"}
	bullet := mustParse(t, "experience[0].bullets[0]")
	if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: bullet, Value: "Led group M&A"}); err != nil {
		t.Errorf("M&A was refused: %v", err)
	}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: bullet, Value: "Led group FP&A"})
	requireUngrounded(t, err, repo, "FP&A")

	// Two names run together are still two: the second is not excused with the opening word.
	ev = Evidence{Text: "Delivered the AWS migration in C# and F#"}
	repo, err = groundingEdit(t, ev, Op{Kind: OpInsert, Path: bullet, Value: "AWS&Azure migration delivered"})
	requireUngrounded(t, err, repo, "Azure")
	if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: bullet, Value: "Delivered the migration in C#&F#"}); err != nil {
		t.Errorf("C#&F# was refused: %v", err)
	}
}

func TestGroundingRefusesAnInventedRole(t *testing.T) {
	repo, err := groundingEdit(t, Evidence{Text: "Led the platform team"}, Op{Kind: OpInsert,
		Path:  mustParse(t, "experience[0]"),
		Value: cv.ExperienceItem{Role: "Staff Engineer", Company: "Globex", Bullets: []string{"Led the platform team"}}})
	requireUngrounded(t, err, repo, "Globex", "Staff")
}

func TestGroundingAllowsRephrasingWhatTheCVAndEvidenceSay(t *testing.T) {
	ev := Evidence{Text: "Kept the payment service up through peak season", Company: "Acme"}
	repo, err := groundingEdit(t, ev,
		Op{Kind: OpSet, Path: mustParse(t, "summary"), Value: "Engineer with ten years of Go and SQL, most recently at Acme"},
		Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Kept Acme's payment service up through peak season"},
	)
	if err != nil {
		t.Fatalf("a faithful rephrasing was refused: %v", err)
	}
	if repo.saves != 1 {
		t.Fatalf("saves = %d, want 1", repo.saves)
	}
}

func TestGroundingKeepsEvidenceUnderTheEmployerItWasBankedUnder(t *testing.T) {
	ev := Evidence{Text: "Learned the billing system", Company: "Initech"}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Learned the billing system"})
	requireUngrounded(t, err, repo, "Initech")

	if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[1].bullets[0]"), Value: "Learned the billing system"}); err != nil {
		t.Fatalf("evidence written under its own employer was refused: %v", err)
	}
}

func TestGroundingRefusesABulletNamingAnotherRolesEmployer(t *testing.T) {
	// Placeless evidence spanning employers must not become a bullet under one of them.
	ev := Evidence{Text: "Used SQL at Acme and Initech"}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Used SQL at Acme and Initech"})
	requireUngrounded(t, err, repo, "Initech")
}

func TestGroundingRefusesARepeatedBullet(t *testing.T) {
	repo := newFakeRepo()
	repo.state.Experience[0].Bullets = []string{"Set up Jenkins jobs running Maven suites and API tests in the CI pipeline"}
	e, _ := newEditor(repo, citedBank{"ev": {Text: "Set up Jenkins jobs for Maven suites and API tests"}})
	err := agentEdit(t, e, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[1]"), EvidenceID: "ev",
		Value: "Set up Jenkins jobs to run Maven suites and API tests in the CI pipeline"})
	requireUngrounded(t, err, repo, "saying the same thing")
}

func TestGroundingJudgesEachOpWhereItLanded(t *testing.T) {
	// The first op shifts Acme to experience[1]; the second addresses it there.
	repo := newFakeRepo()
	e, _ := newEditor(repo, citedBank{
		"role": {Text: "Engineer at Initech, 2024"},
		"acme": {Text: "Shipped the release train", Company: "Acme"},
	})
	err := agentEdit(t, e,
		Op{Kind: OpInsert, Path: mustParse(t, "experience[0]"), EvidenceID: "role", Value: cv.ExperienceItem{Role: "Engineer", Company: "Initech"}},
		Op{Kind: OpInsert, Path: mustParse(t, "experience[1].bullets[0]"), EvidenceID: "acme", Value: "Shipped the release train"},
	)
	if err != nil {
		t.Fatalf("an op addressing its entry's shifted index was refused: %v", err)
	}
}

func TestGroundingDoesNotApplyToTheCandidate(t *testing.T) {
	repo := newFakeRepo()
	e, _ := newEditor(repo, citedBank{})
	if _, _, err := e.Commit(context.Background(), repo.cvID, 1, Change{Actor: ActorCandidate, Origin: OriginEditor,
		Ops: []Op{{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Grew revenue 300% at Globex"}}}); err != nil {
		t.Fatalf("the candidate's own words were checked: %v", err)
	}
}

func TestGroundingLetsAShortBulletChangeItsVerb(t *testing.T) {
	if _, err := groundingEdit(t, Evidence{Text: "Developed REST APIs"}, Op{Kind: OpInsert,
		Path: mustParse(t, "experience[0].bullets[0]"), Value: "Built REST APIs"}); err != nil {
		t.Fatalf("a short rephrased bullet was refused for its opening verb: %v", err)
	}
}

func TestGroundingMatchesAnotherEmployerOnlyAsAWord(t *testing.T) {
	repo := newFakeRepo()
	repo.state.Experience[1].Company = "Meta"
	e, _ := newEditor(repo, citedBank{"ev": {Text: "Implemented metadata indexing", Company: "Acme"}})
	if err := agentEdit(t, e, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), EvidenceID: "ev",
		Value: "Implemented metadata indexing"}); err != nil {
		t.Fatalf("a word containing another employer's name was refused: %v", err)
	}
}

func TestGroundingAllowsSwappingTwoBullets(t *testing.T) {
	repo := newFakeRepo()
	a, b := repo.state.Experience[0].Bullets[0], repo.state.Experience[0].Bullets[1]
	e, _ := newEditor(repo, citedBank{"ev": {Text: a + ". " + b}})
	if err := agentEdit(t, e,
		Op{Kind: OpSet, Path: mustParse(t, "experience[0].bullets[0]"), EvidenceID: "ev", Value: b},
		Op{Kind: OpSet, Path: mustParse(t, "experience[0].bullets[1]"), EvidenceID: "ev", Value: a},
	); err != nil {
		t.Fatalf("swapping two bullets was refused as a repeat: %v", err)
	}
}

func TestGroundingRefusesRepeatsInsideAWholeRole(t *testing.T) {
	repo, err := groundingEdit(t, Evidence{Text: "Engineer at Acme. Ran the payment service"}, Op{Kind: OpInsert,
		Path:  mustParse(t, "experience[0]"),
		Value: cv.ExperienceItem{Role: "Engineer", Company: "Acme", Bullets: []string{"Ran the payment service", "Ran the payment service"}}})
	requireUngrounded(t, err, repo, "saying the same thing")
}

func TestGroundingJudgesEachLeafOfAWholeWriteByItsOwnRule(t *testing.T) {
	// A bullet inside a whole list is prose: its opening verb is not a name.
	if _, err := groundingEdit(t, Evidence{Text: "Developed REST APIs"}, Op{Kind: OpSet,
		Path: mustParse(t, "experience[0].bullets"), Value: []string{"Built REST APIs"}}); err != nil {
		t.Fatalf("a rephrased bullet inside a whole list was refused: %v", err)
	}
	// A stack chip inside a whole role is a chip, lowercase or not.
	repo, err := groundingEdit(t, Evidence{Text: "Engineer at Acme"}, Op{Kind: OpSet,
		Path: mustParse(t, "experience[0]"), Value: cv.ExperienceItem{Role: "Engineer", Company: "Acme", Stack: []string{"kubernetes"}}})
	requireUngrounded(t, err, repo, "kubernetes")
}

func TestGroundingReadsGroupedNumbersWhole(t *testing.T) {
	ev := Evidence{Text: "Processed 1,000,000 requests a day for 1,500 clients"}
	if _, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Processed 1000000 requests a day for 1500 clients"}); err != nil {
		t.Fatalf("the same figures without separators were refused: %v", err)
	}
	repo, err := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Processed 2,000,000 requests a day"})
	requireUngrounded(t, err, repo, "2000000")
}

func TestGroundingTellsEmployersApartByWholeName(t *testing.T) {
	repo := newFakeRepo()
	repo.state.Experience[0].Company = "Metabase"
	e, _ := newEditor(repo, citedBank{"ev": {Text: "Shipped it", Company: "Meta"}})
	err := agentEdit(t, e, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), EvidenceID: "ev", Value: "Shipped it"})
	requireUngrounded(t, err, repo, "Meta")
}
