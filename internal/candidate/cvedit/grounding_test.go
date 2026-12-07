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
func groundingEdit(t *testing.T, ev Evidence, ops ...Op) (error, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	e, _ := newEditor(repo, citedBank{"ev": ev})
	for i := range ops {
		if ops[i].EvidenceID == "" {
			ops[i].EvidenceID = "ev"
		}
	}
	return agentEdit(t, e, ops...), repo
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
	err, repo := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Validated reconciliation across 500+ APIs, cutting defects by 40%"})
	requireUngrounded(t, err, repo, `"500"`, `"40"`)

	if err, _ := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Reconciled responses across more than 120 APIs"}); err != nil {
		t.Fatalf("a rephrasing of the evidence's own figure was refused: %v", err)
	}
}

func TestGroundingRefusesATechnologyOrNameFromNowhere(t *testing.T) {
	ev := Evidence{Text: "Automated the regression suite"}
	err, repo := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"),
		Value: "Automated the regression suite with Playwright on Azure"})
	requireUngrounded(t, err, repo, "Playwright", "Azure")

	// Lowercase does not hide a technology: the skill dictionary still recognises it.
	err, repo = groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "skills[0].items[0]"), Value: "kubernetes"})
	requireUngrounded(t, err, repo, "kubernetes")
}

func TestGroundingRefusesAnInventedRole(t *testing.T) {
	err, repo := groundingEdit(t, Evidence{Text: "Led the platform team"}, Op{Kind: OpInsert,
		Path:  mustParse(t, "experience[0]"),
		Value: cv.ExperienceItem{Role: "Staff Engineer", Company: "Globex", Bullets: []string{"Led the platform team"}}})
	requireUngrounded(t, err, repo, "Globex", "Staff")
}

func TestGroundingAllowsRephrasingWhatTheCVAndEvidenceSay(t *testing.T) {
	ev := Evidence{Text: "Kept the payment service up through peak season", Company: "Acme"}
	err, repo := groundingEdit(t, ev,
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
	err, repo := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Learned the billing system"})
	requireUngrounded(t, err, repo, "Initech")

	if err, _ := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[1].bullets[0]"), Value: "Learned the billing system"}); err != nil {
		t.Fatalf("evidence written under its own employer was refused: %v", err)
	}
}

func TestGroundingRefusesABulletNamingAnotherRolesEmployer(t *testing.T) {
	// Placeless evidence spanning employers must not become a bullet under one of them.
	ev := Evidence{Text: "Used SQL at Acme and Initech"}
	err, repo := groundingEdit(t, ev, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[0]"), Value: "Used SQL at Acme and Initech"})
	requireUngrounded(t, err, repo, "Initech")
}

func TestGroundingRefusesARepeatedBullet(t *testing.T) {
	repo := newFakeRepo()
	repo.state.Experience[0].Bullets = []string{"Set up Jenkins jobs running Maven suites and API tests in the CI pipeline"}
	e, _ := newEditor(repo, citedBank{"ev": {Text: "Set up Jenkins jobs for Maven suites and API tests"}})
	err := agentEdit(t, e, Op{Kind: OpInsert, Path: mustParse(t, "experience[0].bullets[1]"), EvidenceID: "ev",
		Value: "Set up Jenkins jobs to run Maven suites and API tests in the CI pipeline"})
	requireUngrounded(t, err, repo, "repeats bullet 0")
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
	if err, _ := groundingEdit(t, Evidence{Text: "Developed REST APIs"}, Op{Kind: OpInsert,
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
