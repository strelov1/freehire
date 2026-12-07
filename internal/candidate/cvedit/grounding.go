package cvedit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// ErrUngrounded is returned when an agent's claim says something that neither the CV it edits
// nor the evidence it cites says: a number, a name or a technology that appears in neither, a
// bullet banked under one employer written under another, or a repeat of a bullet already on
// the role.
//
// It is the deterministic half of "stay inside what the evidence says". The evidence gate
// answers only whether the cited achievement exists and is the candidate's own; before this
// check, any valid id let arbitrary text through, and the only fidelity check was one the
// model could choose to run after the edit had landed.
var ErrUngrounded = errors.New("cvedit: this edit states something neither the CV nor its evidence says")

// Evidence is what a cited achievement says, as the grounding check reads it.
type Evidence struct {
	// Text is everything the candidate asserted in it: claim, context, metrics and skills.
	Text string
	// Company is the employer the achievement was banked under; empty when it has no place
	// or belongs to a project.
	Company string
}

// shortLeafWords is the length up to which a string whose every word is capitalised reads as a
// name (a company, a role, a skill chip, a project) rather than a phrase, so its first word is
// checked too.
const shortLeafWords = 4

// duplicateSimilarity is the word-set overlap at which two bullets on one role say the same
// thing. A real tailoring run on production wrote one bullet three times, once per
// requirement it hoped to close, with only "running" and "to run" between them.
const duplicateSimilarity = 0.8

var (
	wordPattern     = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}+#]*`)
	numberPattern   = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	sentenceBreak   = regexp.MustCompile(`[.!?;:•]+(?:\s+|$)|\n+|\s+[—–-]\s+`)
	experiencePath  = regexp.MustCompile(`^experience\[(\d+)\]`)
	bulletPath      = regexp.MustCompile(`^(experience|projects)\[(\d+)\]\.bullets\[(\d+)\]$`)
	thousandsMarker = regexp.MustCompile(`(\d),(\d{3})`)
)

// facts is the vocabulary a text can be grounded in: its words, its numbers and the
// technologies the shared skill dictionary recognises in it.
type facts struct {
	words   map[string]bool
	numbers map[string]bool
	skills  map[string]bool
}

func factsOf(text string) facts {
	f := facts{words: map[string]bool{}, numbers: map[string]bool{}, skills: map[string]bool{}}
	for _, w := range wordPattern.FindAllString(text, -1) {
		f.words[strings.ToLower(w)] = true
	}
	for _, n := range numbersIn(text) {
		f.numbers[n] = true
	}
	for _, s := range skilltag.Parse(text, skilltag.WithResumeAcronyms()) {
		f.skills[s] = true
	}
	return f
}

func numbersIn(text string) []string {
	text = thousandsMarker.ReplaceAllString(text, "$1$2")
	return numberPattern.FindAllString(text, -1)
}

// refuseUngrounded checks every claim in an agent's batch against the CV as it stood before
// the batch (the candidate's own text, and earlier edits that passed this same check) plus the
// evidence that claim cites. Rephrasing and reordering pass; a new fact does not.
//
// Ops are applied one at a time so each is judged where it actually landed: an earlier insert
// in the same batch shifts the indices a later op addresses.
func refuseUngrounded(before State, ops []Op, evidence []Evidence) error {
	source := factsOf(stateText(before))
	state := before
	for i, op := range ops {
		next, _, err := Apply(state, []Op{op})
		if err != nil {
			return err
		}
		if assertsAClaim(op) && i < len(evidence) {
			if err := checkClaim(source, evidence[i], op, next); err != nil {
				return err
			}
		}
		state = next
	}
	return nil
}

func checkClaim(source facts, ev Evidence, op Op, after State) error {
	leaves := stringLeaves(op.Value)
	if missing := unsupported(leaves, op.Path, source, factsOf(ev.Text)); len(missing) > 0 {
		return fmt.Errorf("%w: %q says %s, which neither the CV nor the cited evidence states. "+
			"Rephrase, reorder and emphasise what is already there; to add a new fact, ask the "+
			"candidate and record their answer with experience_add first",
			ErrUngrounded, op.Path, quoteList(missing))
	}
	text := strings.Join(leaves, "\n")
	if err := checkEmployer(ev, op, text, after); err != nil {
		return err
	}
	return checkDuplicate(op, after)
}

// isChipPath reports whether a path holds technology chips (a skill group, a role's stack
// line) rather than prose: a chip is checked whole, since it is often written in lowercase.
func isChipPath(p Path) bool {
	shape := shapeOf(p)
	return strings.HasPrefix(shape, "skills") || strings.Contains(shape, ".stack")
}

// unsupported lists the numbers, names and technologies in leaves that appear in no source.
//
// Prose is checked for numbers and capitalised names only. The skill dictionary also tags
// concepts ("analytics", "automation") that a rephrasing legitimately introduces, so on
// production edits it refused faithful sentences; it is consulted for chips, and to accept a
// name spelled differently from its source ("k8s" for Kubernetes).
func unsupported(leaves []string, path Path, sources ...facts) []string {
	g := grounds(sources)
	var missing []string
	seen := map[string]bool{}
	add := func(term string) {
		if key := strings.ToLower(term); !seen[key] {
			seen[key] = true
			missing = append(missing, term)
		}
	}
	text := strings.Join(leaves, "\n")
	for _, n := range numbersIn(text) {
		if !g.has(func(f facts) bool { return f.numbers[n] }) {
			add(n)
		}
	}
	if isChipPath(path) {
		for _, leaf := range leaves {
			if !g.allWords(leaf) && !g.technology(leaf) {
				add(leaf)
			}
		}
		return missing
	}
	for _, w := range namedWords(text, isProsePath(path)) {
		if !g.allWords(w) && !g.technology(w) {
			add(w)
		}
	}
	return missing
}

// grounds is every source a claim may draw on.
type grounds []facts

func (g grounds) has(in func(facts) bool) bool {
	for _, f := range g {
		if in(f) {
			return true
		}
	}
	return false
}

// allWords reports whether every word of s appears in some source.
func (g grounds) allWords(s string) bool {
	for _, w := range wordPattern.FindAllString(s, -1) {
		key := strings.ToLower(w)
		if !g.has(func(f facts) bool { return f.words[key] }) {
			return false
		}
	}
	return true
}

// technology reports whether term is a spelling of a technology some source names.
func (g grounds) technology(term string) bool {
	canon := skilltag.Canonicalize([]string{term}, skilltag.WithResumeAcronyms())
	return len(canon) == 1 && g.has(func(f facts) bool { return f.skills[canon[0]] })
}

// namedWords returns the capitalised words of text that read as names: every one in a name,
// and past the first word of each sentence otherwise, since a sentence's opening verb is
// capitalised by grammar, not because it names anything. In prose (a summary or a bullet)
// nothing is read as a name, so "Built REST APIs" does not have to ground "Built".
func namedWords(text string, prose bool) []string {
	var out []string
	for _, leaf := range strings.Split(text, "\n") {
		name := !prose && isName(leaf)
		for _, sentence := range sentenceBreak.Split(leaf, -1) {
			for i, w := range wordPattern.FindAllString(sentence, -1) {
				if (i == 0 && !name) || w == "I" || !hasUpper(w) || isNumeric(w) {
					continue
				}
				out = append(out, w)
			}
		}
	}
	return out
}

// isProsePath reports whether a path holds sentences: the summary or a bullet.
func isProsePath(p Path) bool {
	shape := shapeOf(p)
	return shape == "summary" || strings.HasSuffix(shape, ".summary") || strings.HasSuffix(shape, ".bullets[]")
}

// isName reports whether a string is a short run of capitalised words ("Acme Corp", "AWS
// Bedrock") rather than a phrase ("Mentored two juniors").
func isName(s string) bool {
	words := wordPattern.FindAllString(s, -1)
	if len(words) == 0 || len(words) > shortLeafWords {
		return false
	}
	for _, w := range words {
		if !isNumeric(w) && !unicode.IsUpper([]rune(w)[0]) {
			return false
		}
	}
	return true
}

func hasUpper(w string) bool {
	for _, r := range w {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

func isNumeric(w string) bool {
	_, err := strconv.ParseFloat(w, 64)
	return err == nil
}

// checkEmployer keeps a claim under the role it belongs to: evidence banked under one employer
// may not become a bullet under another, and a bullet may not name another role's employer —
// the production run that prompted this wrote "used JavaScript at four other companies" as a
// bullet under the candidate's current job.
func checkEmployer(ev Evidence, op Op, text string, after State) error {
	m := experiencePath.FindStringSubmatch(string(op.Path))
	if m == nil {
		return nil
	}
	i, _ := strconv.Atoi(m[1])
	if i >= len(after.Experience) {
		return nil
	}
	here := after.Experience[i].Company
	if ev.Company != "" && here != "" && !sameCompany(here, ev.Company) {
		return fmt.Errorf("%w: %q is under %q, but its evidence was banked under %q. Write it under "+
			"that role instead", ErrUngrounded, op.Path, here, ev.Company)
	}
	for j, other := range after.Experience {
		c := strings.TrimSpace(other.Company)
		if j == i || len(c) < 3 || containsFold(here, c) {
			continue
		}
		if mentions(text, c) {
			return fmt.Errorf("%w: %q is under %q but names %q, another role on this CV. Keep each "+
				"claim under the role where it happened", ErrUngrounded, op.Path, here, c)
		}
	}
	return nil
}

func sameCompany(a, b string) bool { return containsFold(a, b) || containsFold(b, a) }

// mentions reports whether text names name as a whole word: "Meta" is not in "metadata".
func mentions(text, name string) bool {
	text, name = strings.ToLower(text), strings.ToLower(strings.TrimSpace(name))
	for from := 0; name != ""; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(name)
		if !wordRuneBefore(text, start) && !wordRuneAt(text, end) {
			return true
		}
		from = start + 1
	}
	return false
}

func wordRuneBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

func wordRuneAt(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

func containsFold(s, sub string) bool {
	sub = strings.TrimSpace(sub)
	return sub != "" && strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// checkDuplicate refuses a bullet that restates another bullet of the same role.
func checkDuplicate(op Op, after State) error {
	m := bulletPath.FindStringSubmatch(string(op.Path))
	if m == nil {
		return nil
	}
	entry, _ := strconv.Atoi(m[2])
	at, _ := strconv.Atoi(m[3])
	var bullets []string
	switch {
	case m[1] == "experience" && entry < len(after.Experience):
		bullets = after.Experience[entry].Bullets
	case m[1] == "projects" && entry < len(after.Projects):
		bullets = after.Projects[entry].Bullets
	}
	if at >= len(bullets) {
		return nil
	}
	for k, other := range bullets {
		if k != at && similarity(bullets[at], other) >= duplicateSimilarity {
			return fmt.Errorf("%w: %q repeats bullet %d of the same entry (%q). Rewrite that bullet "+
				"instead of adding another", ErrUngrounded, op.Path, k, other)
		}
	}
	return nil
}

// similarity is the Jaccard overlap of two texts' lowercased word sets.
func similarity(a, b string) float64 {
	wa, wb := wordSet(a), wordSet(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	common := 0
	for w := range wa {
		if wb[w] {
			common++
		}
	}
	return float64(common) / float64(len(wa)+len(wb)-common)
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordPattern.FindAllString(s, -1) {
		out[strings.ToLower(w)] = true
	}
	return out
}

// stateText is every string and number in the CV, which is what a claim may rephrase.
func stateText(s State) string { return strings.Join(stringLeaves(s.Document), "\n") }

// stringLeaves returns every string and number inside v, whatever its shape: an op's value
// arrives as a string, a decoded JSON object or a typed struct.
func stringLeaves(v any) []string {
	blob, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var generic any
	if err := json.Unmarshal(blob, &generic); err != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			out = append(out, t)
		case float64:
			// Dates and counts are facts too: a whole inserted role carries its years as numbers.
			out = append(out, strconv.FormatFloat(t, 'f', -1, 64))
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(generic)
	return out
}

func quoteList(terms []string) string {
	quoted := make([]string, len(terms))
	for i, t := range terms {
		quoted[i] = strconv.Quote(t)
	}
	return strings.Join(quoted, ", ")
}
