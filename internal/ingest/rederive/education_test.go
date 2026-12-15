package rederive

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// A picklist source's level survives a re-derive the body alone cannot repeat, while any other
// source's level is re-read, which is how a matcher fix reaches stored rows.
func TestRowEducationLevel(t *testing.T) {
	cases := []struct {
		name, source, description, storedEducation, storedEnglish string
		wantEducation, wantEnglish                                string
	}{
		{
			"profession keeps its picklist levels", "profession",
			"<p>Elvárások: angol nyelvtudás, egyetemi végzettség.</p>", "master", "b2",
			"master", "b2",
		},
		{
			"saramin keeps its picklist education", "saramin",
			"<p>학력: 대졸 이상</p>", "bachelor", "",
			"bachelor", "",
		},
		{
			"another source re-reads the body", "greenhouse",
			"<p>A Bachelor's or Master's degree in Business.</p>", "master", "",
			"bachelor", "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			params, _, _ := Row(db.Job{
				ID: 7, Source: c.source, ExternalID: "board:1", Title: "Analyst", Company: "Acme",
				Description: c.description, EducationLevel: c.storedEducation, EnglishLevel: c.storedEnglish,
			}, nil)
			if params.EducationLevel != c.wantEducation || params.EnglishLevel != c.wantEnglish {
				t.Errorf("levels = (%q, %q), want (%q, %q)",
					params.EducationLevel, params.EnglishLevel, c.wantEducation, c.wantEnglish)
			}
		})
	}
}
