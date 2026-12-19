package jobfacts

import (
	"strings"
	"testing"
)

func TestEnglishLevel(t *testing.T) {
	cases := []struct{ name, desc, want string }{
		{"unstated", "Strong coding skills required.", ""},
		{"english mentioned, no level", "You will write docs in English.", ""},
		// CEFR codes, only in English context.
		{"cefr b2", "English level B2 required.", "b2"},
		{"cefr c1 code before english", "C1 English is a must.", "c1"},
		{"cefr russian context", "Английский язык на уровне B2.", "b2"},
		{"b2b is not b2", "We build B2B SaaS. English is used daily.", ""},
		{"a1 out of context ignored", "Experience with the Audi A1 platform.", ""},
		// Phrase levels (EN).
		{"native", "Native English speaker required.", "native"},
		{"fluent -> c1", "Fluent English is required.", "c1"},
		{"advanced -> c1", "Advanced English, written and spoken.", "c1"},
		{"upper-intermediate -> b2", "Upper-intermediate English or higher.", "b2"},
		{"intermediate -> b1", "Intermediate English is enough.", "b1"},
		{"pre-intermediate -> a2", "Pre-intermediate English acceptable.", "a2"},
		{"elementary -> a1", "Elementary English is fine.", "a1"},
		{"basic -> a2", "Basic English required.", "a2"},
		{"advanced degree is not english", "An advanced degree in CS is required.", ""},
		{"native app is not native english", "Build native iOS apps. English docs provided.", ""},
		// Phrase levels (RU).
		{"english conversational -> b1", "Conversational English is enough.", "b1"},
		{"russian native speaker -> native", "Требуется носитель английского языка.", "native"},
		{"russian fluent -> c1", "Свободный английский обязателен.", "c1"},
		{"russian conversational -> b1", "Нужен разговорный английский.", "b1"},
		{"russian above-average -> b2", "Английский выше среднего.", "b2"},
		{"russian average -> b1", "Английский на среднем уровне.", "b1"},
		{"russian basic -> a2", "Базовый английский достаточно.", "a2"},
		// Phrase levels (PL) — Polish boards (NoFluffJobs, JustJoinIT) state English
		// requirements in Polish; "angielski" is Polish for "English".
		{"polish cefr b2", "Angielski na poziomie min. B2+ -> międzynarodowa współpraca", "b2"},
		{"polish fluent -> c1", "Biegły angielski jest wymagany.", "c1"},
		{"polish advanced -> c1", "Zaawansowana znajomość języka angielskiego.", "c1"},
		{"polish upper-intermediate -> b2", "Wyższy średniozaawansowany angielski.", "b2"},
		{"polish intermediate -> b1", "Średniozaawansowany angielski wystarczy.", "b1"},
		{"polish conversational -> b1", "Komunikatywny angielski.", "b1"},
		{"polish beginner -> a1", "Początkujący angielski jest ok.", "a1"},
		{"polish basic -> a2", "Podstawowa znajomość angielskiego.", "a2"},
		{"polish no english -> none", "Bez angielskiego.", "none"},
		// Minimum-of-several and explicit none.
		{"range takes the floor", "English from intermediate to advanced.", "b1"},
		{"explicit no english -> none", "No English required for this role.", "none"},
		{"positive beats no-english phrase", "B2 English; no advanced English needed.", "b2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EnglishLevel(c.desc); got != c.want {
				t.Errorf("EnglishLevel(%q) = %q, want %q", c.desc, got, c.want)
			}
		})
	}
}

// EnglishLevel's near/spanNear matching is O(#keyword-matches × #phrase-matches) in the
// worst case, so a description with no upper bound could turn one job's derivation into
// a CPU-bound stall on the per-job ingest path (a scraped/SEO-padded posting repeating
// "english"/CEFR-like tokens without ever pairing them closely). A real signal placed
// past englishScanMaxRunes must be invisible to EnglishLevel — proof the input is
// actually bounded, not just that the matching is fast on realistic descriptions.
func TestEnglishLevelIgnoresContentPastTheLengthCap(t *testing.T) {
	padding := strings.Repeat("x ", englishScanMaxRunes) // far past the cap on its own
	beyondCap := padding + "Advanced English is required."
	if got := EnglishLevel(beyondCap); got != "" {
		t.Errorf("EnglishLevel returned %q for a signal placed past the length cap, want \"\" (the cap must apply before matching)", got)
	}

	// The same signal, comfortably inside the cap, is still found — the cap must not
	// suppress an ordinary, in-range description.
	withinCap := "Advanced English is required." + strings.Repeat("x", 100)
	if got := EnglishLevel(withinCap); got != "c1" {
		t.Errorf("EnglishLevel(%q) = %q, want %q", withinCap, got, "c1")
	}
}
