package mcpapp

// researchResults adapts a search_jobs answer to the deep-research search shape.
func researchResults(r SearchJobsResult) ResearchResults {
	hits := make([]ResearchHit, 0, len(r.Jobs))
	for _, j := range r.Jobs {
		hits = append(hits, ResearchHit{ID: j.Slug, Title: researchTitle(j), URL: researchURL(j)})
	}
	return ResearchResults{Results: hits}
}

// researchDocument adapts a get_job answer to the deep-research fetch shape.
func researchDocument(j JobResult) ResearchDocument {
	return ResearchDocument{
		ID:    j.Slug,
		Title: researchTitle(j.JobSummary),
		Text:  j.Description,
		URL:   researchURL(j.JobSummary),
		Metadata: ResearchMetadata{
			Company:    j.Company,
			Location:   j.Location,
			Source:     j.Source,
			PostedAt:   j.PostedAt,
			Reality:    j.Reality,
			GhostLevel: j.GhostLevel,
		},
	}
}

// researchTitle names the employer in the title: a research report lists sources by title,
// and "Senior Go Engineer" alone says nothing about whose role it is.
func researchTitle(j JobSummary) string {
	title := j.Title
	if j.Company != "" {
		title += " — " + j.Company
	}
	// The research search shape has no separate field for the source credit.
	if j.Source == "cerulean" {
		title += " (via Cerulean)"
	}
	return title
}

// Cite the original posting where its source requires attribution. Other listings use the
// freehire page, or the apply redirect when the deployment has no origin configured.
func researchURL(j JobSummary) string {
	if j.SourceURL != "" {
		return j.SourceURL
	}
	if j.URL != "" {
		return j.URL
	}
	return j.ApplyURL
}
