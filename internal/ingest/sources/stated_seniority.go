package sources

import (
	"github.com/strelov1/freehire/internal/dict/classify"
	"github.com/strelov1/freehire/internal/dict/normalize"
)

// StatedSeniority is the level the platform states, or "" where only the posting's text can tell.
// Platforms file executives each in its own way ("executive" for any manager, "director" for a
// lead), so a head, a director, a VP or a chief officer is read from the title, and from the
// description where it states who is hired.
func StatedSeniority(j Job) string {
	title := classify.Parse(normalize.CleanTitle(normalize.DecodeText(j.Title))).Seniority
	if classify.IsExecutive(title) || classify.IsExecutive(j.Seniority) {
		return ""
	}
	return j.Seniority
}
