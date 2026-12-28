package llm

import (
	"slices"
	"strings"
	"testing"
)

func TestMapStringsClipsEachEntry(t *testing.T) {
	got := MapStrings([]string{"  short ", "ünïcödé text", ""}, 8)
	if want := []string{"short", "ünïcödé", ""}; !slices.Equal(got, want) {
		t.Errorf("MapStrings = %q, want %q", got, want)
	}
}

func TestMapEntriesKeepsWhatFnKeeps(t *testing.T) {
	trim := func(s string) (string, bool) { s = strings.TrimSpace(s); return s, s != "" }
	if got := MapEntries([]string{" a ", "  ", "b"}, trim); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("MapEntries = %q, want a and b", got)
	}
	if got := MapEntries([]string{" "}, trim); got != nil {
		t.Errorf("MapEntries with nothing kept = %q, want nil", got)
	}
}
