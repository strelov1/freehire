package handler

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/candidate/atscheck"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// The fit-analysis and ATS tools are served to an OAuth grant and a full-scope key alike, as
// their REST routes take a key.
func TestMCPFitTools_ServedToGrantsAndKeys(t *testing.T) {
	names := func(tools []assistant.Tool) []string {
		out := make([]string, 0, len(tools))
		for _, tool := range tools {
			out = append(out, tool.Name)
		}
		return out
	}
	h := &assistantHandlers{}
	for set, tools := range map[string][]string{
		"grant": names(mcpAccountTools(h, testMCPOrigin)),
		"key":   names(mcpKeyTools(h, testMCPOrigin)),
	} {
		for _, want := range []string{"fit_analysis_get", "fit_analysis_run", "ats_report", "ats_review"} {
			if !slices.Contains(tools, want) {
				t.Errorf("%s toolset lacks %s", set, want)
			}
		}
	}
}

func callMCPTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

// ats_report runs GET /me/profile/ats-report's handler as the caller and needs no query: the
// role is the profile's specializations.
func TestMCPATSReport_ReadsTheStoredCVsReport(t *testing.T) {
	h := &assistantHandlers{resume: &resumeHandlers{
		userProfile: userprofile.New(ownedProfile()),
		facets:      atsFacets(),
		resume:      storeWithCV(t, "Backend engineer.\nSkills\nGolang, Kafka"),
		atsAnalyzer: atscheck.NewAnalyzer(nil),
		atsCache:    newFakeATSCache(),
	}}
	session := connectMCPTools(t, mcpKeyTools(h, testMCPOrigin), "1")
	text, failed := callMCPTool(t, session, "ats_report", nil)
	if failed || !strings.Contains(text, `"has_cv":true`) || !strings.Contains(text, "strong_keywords") {
		t.Fatalf("ats_report = %q (failed %v), want the stored CV's report", text, failed)
	}
}

// With no plan store a model-calling tool never runs: an unreadable plan never authorises.
func TestMCPModelTools_RefuseWithoutAPlan(t *testing.T) {
	h := &assistantHandlers{matchH: &matchHandlers{}, resume: &resumeHandlers{}}
	session := connectMCPTools(t, mcpKeyTools(h, testMCPOrigin), "1")
	for name, args := range map[string]map[string]any{
		"fit_analysis_run": {"job_slug": "some-job"},
		"ats_review":       nil,
	} {
		if text, failed := callMCPTool(t, session, name, args); !failed || !strings.Contains(text, "plan information is unavailable") {
			t.Errorf("%s = %q (failed %v), want the 503 refusal", name, text, failed)
		}
	}
	if text, failed := callMCPTool(t, session, "fit_analysis_get", map[string]any{"job_slug": " "}); !failed || !strings.Contains(text, "job_slug is required") {
		t.Errorf("fit_analysis_get with a blank slug = %q (failed %v)", text, failed)
	}
}
