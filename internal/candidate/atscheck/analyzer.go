package atscheck

import (
	"context"
	"fmt"
	"strings"

	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/llm"
)

const (
	// maxCVRunes caps the user-supplied CV text sent to the model.
	maxCVRunes = 24000
	// maxSuggestionRunes / maxSuggestions bound the model's advice so a verbose answer can't
	// blow up the stored payload.
	maxSuggestionRunes = 240
	maxSuggestions     = 6
)

// Analyzer runs the optional LLM qualitative review of a CV. A nil client (LLM
// unconfigured) makes Analyze a no-op so the caller degrades to the deterministic score.
type Analyzer struct {
	client *llm.Client
}

// As returns an analyzer spending as `caller`, so one review is billed to the candidate's
// own gateway credential. Nil-safe. It takes a caller, not a client, so the analyzer keeps
// whatever it was built with.
func (a *Analyzer) As(caller llm.Caller) *Analyzer {
	if a == nil {
		return a
	}
	clone := *a
	clone.client = a.client.AsCaller(caller)

	return &clone
}

// NewAnalyzer wraps an llm.Client. client may be nil (LLM unconfigured).
func NewAnalyzer(client *llm.Client) *Analyzer {
	return &Analyzer{client: client}
}

// Review is the LLM's qualitative answer: a content-quality score and short,
// actionable suggestions. JSON is the wire contract (generated to TS and persisted).
type Review struct {
	ContentQuality int      `json:"content_quality"`
	Suggestions    []string `json:"suggestions"`
}

// Analyze asks the model for a content-quality score (0-100) and a few improvement
// suggestions over the candidate's contact-free résumé projection; it never sends the raw CV.
// De-identification is the argument's type: resumeextract.Professional names the fields a
// model may see, so a newly added field is withheld until added there too. Returns (nil,
// nil) when unconfigured. The model is untrusted: the score is clamped and suggestions are
// trimmed, length-bounded and capped.
func (a *Analyzer) Analyze(ctx context.Context, candidate resumeextract.Professional) (*Review, error) {
	if a == nil || a.client == nil {
		return nil, nil
	}
	prompt, err := reviewUserPrompt(candidate)
	if err != nil {
		return nil, err
	}
	raw, err := a.client.GenerateJSON(ctx, reviewSystemPrompt(), prompt)
	if err != nil {
		return nil, fmt.Errorf("atscheck: analyze: %w", err)
	}
	var out Review
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &out); err != nil {
		return nil, fmt.Errorf("atscheck: parse review: %w", err)
	}
	out.sanitize()
	return &out, nil
}

// sanitize clamps the score and trims/bounds/caps the suggestions.
func (r *Review) sanitize() {
	r.ContentQuality = clamp(r.ContentQuality)
	cleaned := make([]string, 0, len(r.Suggestions))
	for _, s := range r.Suggestions {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		cleaned = append(cleaned, llm.TruncateRunes(s, maxSuggestionRunes))
		if len(cleaned) >= maxSuggestions {
			break
		}
	}
	r.Suggestions = cleaned
}

// reviewSystemPrompt pins the JSON contract. A function so buildSystemPrompt-style tests can
// call it.
func reviewSystemPrompt() string {
	var b strings.Builder
	b.WriteString("You are a senior technical recruiter reviewing a candidate's structured résumé ")
	b.WriteString("(JSON — experience highlights, summary, skills). Return ONLY a JSON object.\n\n")
	b.WriteString("Return exactly these keys:\n")
	b.WriteString("- \"content_quality\": integer 0-100. How strong the writing is for a human recruiter: ")
	b.WriteString("action verbs over passive phrasing, quantified achievements over responsibility lists. ")
	b.WriteString("100 = excellent; low = weak.\n")
	b.WriteString("- \"suggestions\": an array of 3 to 6 short, concrete, actionable improvement sentences ")
	b.WriteString("(e.g. replace a weak verb, quantify a bullet, flag a date inconsistency). Each ≤ 200 ")
	b.WriteString("characters. Base every judgement only on the résumé provided; do not invent facts.\n")
	return b.String()
}

// reviewUserPrompt carries the (bounded) contact-free résumé projection.
func reviewUserPrompt(candidate resumeextract.Professional) (string, error) {
	blob, err := json.Marshal(candidate)
	if err != nil {
		return "", fmt.Errorf("atscheck: marshal candidate: %w", err)
	}
	return "Résumé (structured, JSON):\n" + llm.TruncateRunes(string(blob), maxCVRunes) + "\n", nil
}
