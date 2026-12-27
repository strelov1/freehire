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
	wordPattern    = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}+#]*`)
	namePattern    = regexp.MustCompile(`\b[A-Z]{1,2}&[A-Z]\b|` + wordPattern.String()) // "M&A" is one name, "AWS&Azure" two
	numberPattern  = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	sentenceBreak  = regexp.MustCompile(`[.!?;:•]+(?:\s+|$)|\n+|\s+[—–-]\s+`)
	experiencePath = regexp.MustCompile(`^experience\[(\d+)\]`)
	bulletPath     = regexp.MustCompile(`^(experience|projects)\[(\d+)\]\.bullets\[\d+\]$`)
	bulletLeaf     = regexp.MustCompile(`bullets\[\d+\]$`)
	entryPath      = regexp.MustCompile(`^(?:experience|projects)\[\d+\](?:\.bullets)?$`)
	groupedInteger = regexp.MustCompile(`\d{1,3}(?:,\d{3})+\b`)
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
	for _, s := range skilltag.Parse(text, skilltag.WithResumeAcronyms(), skilltag.WithSpellingsOnly()) {
		f.skills[s] = true
	}
	return f
}

func numbersIn(text string) []string {
	text = groupedInteger.ReplaceAllStringFunc(text, func(n string) string { return strings.ReplaceAll(n, ",", "") })
	return numberPattern.FindAllString(text, -1)
}

// refuseUngrounded checks every claim in an agent's batch against the CV as it stood before
// the batch (the candidate's own text, and earlier edits that passed this same check) plus the
// evidence that claim cites. Rephrasing and reordering pass; a new fact does not.
//
// Ops are applied one at a time so each is judged where it actually landed: an earlier insert
// in the same batch shifts the indices a later op addresses. Repeats are judged on the finished
// batch, so swapping two bullets with two sets is not mistaken for writing one twice.
func refuseUngrounded(before State, ops []Op, evidence []Evidence) error {
	source := factsOf(stateText(before))
	state := before
	var touched []touchedList
	for i, op := range ops {
		next, _, err := Apply(state, []Op{op})
		if err != nil {
			return err
		}
		if assertsAClaim(op) && i < len(evidence) {
			if err := checkClaim(source, evidence[i], op, next); err != nil {
				return err
			}
			if m := bulletPath.FindStringSubmatch(string(op.Path)); m != nil {
				entry, _ := strconv.Atoi(m[2])
				touched = append(touched, touchedList{op.Path, m[1], entry, len(repeats(bulletsOf(state, m[1], entry)))})
			}
		}
		state = next
	}
	for _, t := range touched {
		if pairs := repeats(bulletsOf(state, t.section, t.entry)); len(pairs) > t.repeatsBefore {
			return repeatError(t.path, pairs[len(pairs)-1])
		}
	}
	return nil
}

// touchedList is a bullet list a claim wrote to, and how many repeats it held before that.
type touchedList struct {
	path          Path
	section       string
	entry         int
	repeatsBefore int
}

func checkClaim(source facts, ev Evidence, op Op, after State) error {
	leaves := leavesAt(op.Path, op.Value)
	if missing := unsupported(leaves, source, factsOf(ev.Text)); len(missing) > 0 {
		return fmt.Errorf("%w: %q says %s, which neither the CV nor the cited evidence states. "+
			"Rephrase, reorder and emphasise what is already there; to add a new fact, ask the "+
			"candidate and record their answer with experience_add first",
			ErrUngrounded, op.Path, quoteList(missing))
	}
	texts := make([]string, len(leaves))
	for i, l := range leaves {
		texts[i] = l.text
	}
	if err := checkEmployer(ev, op, strings.Join(texts, "\n"), after); err != nil {
		return err
	}
	// A whole entry or bullet list arrives at once: its own bullets must not repeat each other.
	if entryPath.MatchString(string(op.Path)) {
		var supplied []string
		for _, l := range leaves {
			if bulletLeaf.MatchString(string(l.path)) {
				supplied = append(supplied, l.text)
			}
		}
		if pairs := repeats(supplied); len(pairs) > 0 {
			return repeatError(op.Path, pairs[0])
		}
	}
	return nil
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
func unsupported(leaves []leaf, sources ...facts) []string {
	g := grounds(sources)
	var missing []string
	seen := map[string]bool{}
	add := func(term string) {
		if key := strings.ToLower(term); !seen[key] {
			seen[key] = true
			missing = append(missing, term)
		}
	}
	for _, l := range leaves {
		for _, n := range numbersIn(l.text) {
			if !g.has(func(f facts) bool { return f.numbers[n] }) {
				add(n)
			}
		}
		if isChipPath(l.path) {
			if !g.allWords(l.text) && !g.technology(l.text) {
				add(l.text)
			}
			continue
		}
		for _, w := range namedWords(l.text, isProsePath(l.path)) {
			if !g.allWords(w) && !g.technology(w) {
				add(w)
			}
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

// technology reports whether term is a spelling of a technology some source names. One kind of a
// craft is no spelling of another ("operational risk" of "market risk"), so both sides are read
// with the spellings alone (WithSpellingsOnly) and only its own words prove a kind.
func (g grounds) technology(term string) bool {
	canon := skilltag.Canonicalize([]string{term}, skilltag.WithResumeAcronyms(), skilltag.WithSpellingsOnly())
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
			for i, w := range namePattern.FindAllString(sentence, -1) {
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
		if j == i || len(c) < 3 || mentions(here, c) {
			continue
		}
		if mentions(text, c) {
			return fmt.Errorf("%w: %q is under %q but names %q, another role on this CV. Keep each "+
				"claim under the role where it happened", ErrUngrounded, op.Path, here, c)
		}
	}
	return nil
}

func sameCompany(a, b string) bool { return mentions(a, b) || mentions(b, a) }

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

func bulletsOf(s State, section string, entry int) []string {
	switch {
	case section == "experience" && entry < len(s.Experience):
		return s.Experience[entry].Bullets
	case section == "projects" && entry < len(s.Projects):
		return s.Projects[entry].Bullets
	}
	return nil
}

// repeats lists the pairs of bullets that say the same thing.
func repeats(bullets []string) [][2]string {
	var out [][2]string
	for i := range bullets {
		for j := i + 1; j < len(bullets); j++ {
			if similarity(bullets[i], bullets[j]) >= duplicateSimilarity {
				out = append(out, [2]string{bullets[i], bullets[j]})
			}
		}
	}
	return out
}

func repeatError(p Path, pair [2]string) error {
	return fmt.Errorf("%w: %q leaves two bullets of the same entry saying the same thing (%q and %q). "+
		"Rewrite the existing bullet instead of adding another", ErrUngrounded, p, pair[0], pair[1])
}

// similarity is the Jaccard overlap of two texts' lowercased word sets.
func similarity(a, b string) float64 {
	return jaccard(wordSet(a), wordSet(b))
}

func wordSet(s string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range wordPattern.FindAllString(s, -1) {
		out[strings.ToLower(w)] = struct{}{}
	}
	return out
}

// stateText is every string and number in the CV, which is what a claim may rephrase.
func stateText(s State) string {
	leaves := leavesAt("", s.Document)
	texts := make([]string, len(leaves))
	for i, l := range leaves {
		texts[i] = l.text
	}
	return strings.Join(texts, "\n")
}

// leaf is one string or number inside a written value, with its own address: a whole role
// holds prose (bullets), names (role, company) and chips (stack), each checked by its own rule.
type leaf struct {
	path Path
	text string
}

// leavesAt returns every string and number inside v, addressed from at. An op's value arrives
// as a string, a decoded JSON object or a typed struct.
func leavesAt(at Path, v any) []leaf {
	blob, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var generic any
	if err := json.Unmarshal(blob, &generic); err != nil {
		return nil
	}
	var out []leaf
	var walk func(Path, any)
	walk = func(p Path, x any) {
		switch t := x.(type) {
		case string:
			out = append(out, leaf{p, t})
		case float64:
			// Dates and counts are facts too: a whole inserted role carries its years as numbers.
			out = append(out, leaf{p, strconv.FormatFloat(t, 'f', -1, 64)})
		case []any:
			for i, e := range t {
				walk(Path(fmt.Sprintf("%s[%d]", p, i)), e)
			}
		case map[string]any:
			for k, e := range t {
				if p == "" {
					walk(Path(k), e)
				} else {
					walk(p+"."+Path(k), e)
				}
			}
		}
	}
	walk(at, generic)
	return out
}

func quoteList(terms []string) string {
	quoted := make([]string, len(terms))
	for i, t := range terms {
		quoted[i] = strconv.Quote(t)
	}
	return strings.Join(quoted, ", ")
}
