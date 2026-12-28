package normalize

import "testing"

func TestDropMarks(t *testing.T) {
	for in, want := range map[string]string{
		"híbrida": "hibrida",
		"Días":    "Dias",
		"kuće":    "kuce",
		"trợ lý":  "tro ly",
		"łódź":    "łodz", // no decomposition for ł: the Polish and Vietnamese callers fold ł and đ themselves
		"đ ı":     "đ ı",
		"plain":   "plain",
		"":        "",
	} {
		if got := DropMarks(in); got != want {
			t.Errorf("DropMarks(%q) = %q, want %q", in, got, want)
		}
	}
}
