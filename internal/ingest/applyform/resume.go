package applyform

import "strings"

// resumeIDs are the identifiers the platforms give their résumé control: the plain `resume`
// and `cv`, and Teamtailor's own name attribute (teamtailor.go), whose label is written in the
// board's language ("Upload CV", "Ladda upp CV", "Anexar currículo"), so only the identifier
// is stable.
var resumeIDs = map[string]bool{"resume": true, "cv": true, "candidate[resume_remote_url]": true}

// IsResumeID reports whether a control id is a platform's résumé upload. Ashby keys its
// built-ins as `_systemfield_<name>`, so the prefix is stripped first. One list for
// internal/api/atsapply, which uploads the approved CV into that control, and internal/api/ojcp,
// which tells agents a posting can be submitted because it does: the two must agree.
func IsResumeID(id string) bool {
	return resumeIDs[strings.TrimPrefix(strings.ToLower(strings.TrimSpace(id)), "_systemfield_")]
}
