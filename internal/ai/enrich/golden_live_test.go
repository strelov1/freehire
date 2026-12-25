//go:build llmlive

// Golden-set eval, live layer: asks the configured model about every case in
// testdata/golden/enrich.json, scores the answers and prints the per-case and total score.
// It costs one real call per case, so it is behind the llmlive tag and never runs in CI.
//
//	make eval                      # score the model, change nothing
//	make eval-record               # also rewrite the offline fixtures from this run
//
// Knobs (environment): EVAL_LIMIT=n runs only the first n cases, EVAL_MIN_SCORE=0.8 is the
// total below which the run fails, EVAL_RECORD=1 rewrites each run case's recorded answer
// and floor, and stamps the model. Recording a partial run updates only the cases it ran.
package enrich

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ai/evalkit"
	"github.com/strelov1/freehire/internal/platform/json"
)

func TestLive_GoldenEval(t *testing.T) {
	c := liveClient(t)
	p := NewLangChainProvider(c)
	f := loadGolden(t)

	limit := len(f.Cases)
	if v, err := strconv.Atoi(os.Getenv("EVAL_LIMIT")); err == nil && v > 0 && v < limit {
		limit = v
	}
	minScore := 0.8
	if v, err := strconv.ParseFloat(os.Getenv("EVAL_MIN_SCORE"), 64); err == nil {
		minScore = v
	}

	var scored []evalkit.Case
	for i := range f.Cases[:limit] {
		gc := &f.Cases[i]
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		raw, err := p.generate(ctx, gc.Input.job())
		cancel()
		if err != nil {
			t.Errorf("%s: model call failed: %v", gc.Name, err)
			scored = append(scored, evalkit.Case{Name: gc.Name})
			continue
		}

		e, err := processGolden(raw)
		if err != nil {
			t.Logf("%s: answer does not process: %v\nanswer: %s", gc.Name, err, raw)
			// Not recorded: an answer the code cannot process would break the offline layer.
			scored = append(scored, evalkit.Case{Name: gc.Name})
			continue
		}
		if problems := invalidAnswer(*gc, e); len(problems) > 0 {
			// Not recorded: the offline gate would fail on it.
			t.Logf("%s: answer not recorded: %v", gc.Name, problems)
			scored = append(scored, evalkit.Case{Name: gc.Name})
			continue
		}
		sc := scoreGolden(*gc, e)
		prev := *gc
		gc.Recorded, gc.Floor = raw, sc.Score()
		if tooWeak(*gc) {
			// Keep the old recording: this one would fail the offline teeth check.
			t.Logf("%s: recording not kept, a trivial answer would reach its floor", gc.Name)
			gc.Recorded, gc.Floor = prev.Recorded, prev.Floor
		}
		scored = append(scored, sc)
	}

	t.Log("\n" + evalkit.Format("enrich golden eval, model "+os.Getenv("LLM_MODEL"), scored))

	if os.Getenv("EVAL_RECORD") == "1" {
		f.Model = os.Getenv("LLM_MODEL")
		out, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			t.Fatalf("marshal fixtures: %v", err)
		}
		if err := os.WriteFile(goldenPath, append(out, '\n'), 0o600); err != nil {
			t.Fatalf("write %s: %v", goldenPath, err)
		}
		t.Logf("recorded %d case(s) into %s", limit, goldenPath)
	}

	if total := evalkit.Total(scored); total < minScore {
		t.Errorf("total score %.3f is below EVAL_MIN_SCORE %.2f", total, minScore)
	}
}
