package handler

import (
	"context"
	"strings"

	"github.com/go-faster/jx"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/identity/auth"
)

// profileTransferMCPTools are the export and import of the whole profile over MCP. Each runs
// the handler behind GET /me/profile/export or POST /me/profile/import under
// auth.AgentContext, so an agent meets exactly what a keyed REST caller meets.
func (h *assistantHandlers) profileTransferMCPTools() []assistant.Tool {
	looseObject := func(description string) map[string]any {
		return map[string]any{"type": "object", "description": description}
	}
	return []assistant.Tool{
		{
			Name: "profile_export", Title: "Export my profile as JSON", Effect: assistant.EffectReads, Idempotent: true,
			Description: "The user's whole profile as one JSON document (format freehire.profile, version 1): " +
				"`profile` (job-search preferences), `about` (headline, summary, years, languages, certifications, " +
				"education) and `experience` (every place with its achievements, plus unplaced achievements, each " +
				"with its provenance). No contacts.",
			Schema: objectSchema(map[string]any{
				"sections": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string", "enum": profileSections},
					"description": "Sections to export; leave out for all three.",
				},
			}),
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				var in struct {
					Sections []string `json:"sections"`
				}
				if err := assistant.DecodeArgs(raw, &in); err != nil {
					return nil, err
				}
				params := apigen.ExportProfileParams{}
				if len(in.Sections) > 0 {
					params.Sections = apigen.NewOptString(strings.Join(in.Sections, ","))
				}
				return okData(h.transferH.ExportProfile(auth.AgentContext(ctx, userID), params))
			},
		},
		{
			Name: "profile_import", Title: "Import my profile from JSON", Effect: assistant.EffectOverwrites,
			Description: "Load a freehire.profile JSON document, whole or in parts. This changes the user's " +
				"account, so say what you are about to load and get their agreement first. Send any of the three " +
				"sections. In `profile` and `about` a field you send REPLACES the stored one and a field you leave " +
				"out stays. `experience` only adds: places match existing ones on company and role (blanks filled), " +
				"achievements already in the bank are skipped, nothing is deleted, so a big bank can be sent in " +
				"several calls (at most 300 places and 3000 achievements per call) and repeating a call is harmless. " +
				"Achievements imported here land agent_inferred, whatever label the file carries: they cannot be " +
				"cited on a CV until the user confirms each one. The result lists the sections imported, any that failed and why, skills not in " +
				"the dictionary, and how many places and achievements were created or skipped.",
			Idempotent: true,
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"format":     map[string]any{"type": "string", "enum": []string{profileDocumentFormat}},
					"version":    map[string]any{"type": "integer"},
					"profile":    looseObject("Job-search preferences: specializations, skills, seniorities, excluded_skills, excluded_sources, excluded_companies, job_languages, titles, location_preferences."),
					"about":      looseObject("Headline, summary, total_years, languages, certifications, education."),
					"experience": looseObject("{employments: [{kind, company|name, role, start, end, current, summary, location, link, stack, achievements: [{claim, context, metrics, skills, provenance}]}], unplaced: [achievement]}."),
				},
				"additionalProperties": true,
			},
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				return okData(h.transferH.ImportProfile(auth.AgentContext(ctx, userID), jx.Raw(raw)))
			},
		},
	}
}
