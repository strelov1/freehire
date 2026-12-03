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
	text := j.Description
	if j.SourceURL != "" {
		text += "\n\nListed on Cerulean: " + j.SourceURL
	}
	return ResearchDocument{
		ID:    j.Slug,
		Title: researchTitle(j.JobSummary),
		Text:  text,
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
	if j.SourceURL != "" {
		title += " (via Cerulean)"
	}
	return title
}

// researchURL is the posting's freehire page, or the apply redirect where this deployment has
// no origin configured — a citation needs SOME link a person can follow.
func researchURL(j JobSummary) string {
	if j.URL != "" {
		return j.URL
	}
	return j.ApplyURL
}
