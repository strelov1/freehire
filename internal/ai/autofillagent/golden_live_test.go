//go:build llmlive

// Golden-set eval, live layer: asks the configured model about every case in
// testdata/golden/autofill.json, scores the answers and prints the per-case and total
// score. It costs one real call per case, so it is behind the llmlive tag and never runs
// in CI. Knobs and the recording mode are the same as the enrichment eval; see
// internal/ai/enrich/golden_live_test.go.
//
//	make eval          # score the model, change nothing
//	make eval-record   # also rewrite the offline fixtures from this run
package autofillagent

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ai/evalkit"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/llm"
)

func TestLive_GoldenEval(t *testing.T) {
	s := llm.Settings{
		BaseURL: os.Getenv("LLM_BASE_URL"),
		APIKey:  os.Getenv("LLM_API_KEY"),
		Model:   os.Getenv("LLM_MODEL"),
	}
	if !s.Enabled() {
		t.Skip("LLM_BASE_URL/LLM_API_KEY/LLM_MODEL not set")
	}
	client, flush, err := llm.NewClient(s, "measure")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(flush)
	planner := LLMPlanner{Client: client}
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
		var raw string
		if gc.Kind == "choose" {
			raw, err = planner.chooseRaw(ctx, *gc.Question, gc.Options, gc.Profile)
		} else {
			raw, err = planner.planRaw(ctx, gc.Fields, gc.Profile)
		}
		cancel()
		if err != nil {
			t.Errorf("%s: model call failed: %v", gc.Name, err)
			scored = append(scored, evalkit.Case{Name: gc.Name})
			continue
		}

		sc, err := scoreGolden(*gc, raw)
		if err != nil {
			// Not recorded: an answer the parser rejects would break the offline layer.
			t.Logf("%s: answer does not parse: %v\nanswer: %s", gc.Name, err, raw)
			scored = append(scored, evalkit.Case{Name: gc.Name})
			continue
		}
		prev := *gc
		gc.Recorded, gc.Floor = raw, sc.Score()
		if tooWeak(*gc) {
			// Keep the old recording: this one would fail the offline teeth check.
			t.Logf("%s: recording not kept, a trivial answer would reach its floor", gc.Name)
			gc.Recorded, gc.Floor = prev.Recorded, prev.Floor
		}
		scored = append(scored, sc)
	}

	t.Log("\n" + evalkit.Format("autofill golden eval, model "+os.Getenv("LLM_MODEL"), scored))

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
