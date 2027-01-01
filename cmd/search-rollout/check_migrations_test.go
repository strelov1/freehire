package main

import "testing"

func TestDestructiveColumnChanges(t *testing.T) {
	for _, sql := range []string{
		"ALTER TABLE jobs DROP COLUMN description",
		"ALTER TABLE jobs DROP description",
		"ALTER TABLE jobs RENAME COLUMN description TO body",
		"ALTER TABLE jobs RENAME description TO body",
		`ALTER TABLE ONLY public.jobs DROP IF EXISTS "job description" CASCADE;`,
		`ALTER TABLE jobs ADD body text, DROP /* obsolete */ description;`,
		`ALTER TABLE jobs RENAME "job description" TO body;`,
	} {
		if !destructive.MatchString(stripComments(sql)) {
			t.Errorf("missed destructive change: %s", sql)
		}
	}
	for _, sql := range []string{
		"ALTER TABLE jobs ADD description text",
		"ALTER TABLE jobs ALTER description DROP DEFAULT",
		"ALTER TABLE jobs DROP CONSTRAINT description_required",
		"DROP INDEX jobs_description_idx",
	} {
		if found := destructive.FindString(sql); found != "" {
			t.Errorf("unexpected destructive change %q in %s", found, sql)
		}
	}
}
