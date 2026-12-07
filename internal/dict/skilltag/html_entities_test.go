package skilltag

import (
	"slices"
	"testing"
)

// A description is stored as HTML whose text is entity-escaped: on prod 2026-12-07 a third
// of open postings carried &amp;. An alias spelled with & ("GD&T", "MITRE ATT&CK") must
// match through the escape, and an escaped "<" in the text must not swallow what follows
// as if it opened a tag.
func TestParse_DecodesHTMLEntities(t *testing.T) {
	got := Parse("<p>Experience with GD&amp;T drawings and MITRE ATT&amp;CK mapping.</p>" +
		"<p>Parcels &lt;3kg, then Python&nbsp;scripting &gt; spreadsheets.</p>")
	for _, want := range []string{"gd-t", "mitre-attack", "python"} {
		if !slices.Contains(got, want) {
			t.Errorf("Parse missed %q: got %v", want, got)
		}
	}
}

// Parse strips the same text twice, so a second pass must change nothing.
func TestStripMarkup_DecodesEntitiesAfterDroppingTags(t *testing.T) {
	got := stripMarkup("<b>R&amp;D</b> &lt;b&gt;not a tag&lt;/b&gt; &#39;Go&#39;&nbsp;team")
	want := " R&D   b not a tag /b  'Go' team"
	if got != want {
		t.Errorf("stripMarkup = %q, want %q", got, want)
	}
	if again := stripMarkup(got); again != got {
		t.Errorf("second stripMarkup = %q, want it unchanged", again)
	}
}
