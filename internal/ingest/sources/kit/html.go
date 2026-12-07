package kit

import (
	"bytes"
	"reflect"
	"strings"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/flexjson"
	"github.com/strelov1/freehire/internal/platform/json"
)

// DOM and schema.org helpers shared by the adapters whose detail page is server-rendered
// HTML. They carry no platform-specific logic; an adapter selects the elements it needs by
// tag/attr/itemprop.

// Walk visits nodes depth-first, descending into a node's children only while visit returns
// true for it.
func Walk(n *html.Node, visit func(*html.Node) bool) {
	if !visit(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		Walk(c, visit)
	}
}

// Attr returns the value of the named attribute, or "".
func Attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// TextContent returns the concatenated text of n's descendants, trimmed.
func TextContent(n *html.Node) string {
	var b strings.Builder
	Walk(n, func(c *html.Node) bool {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
		return true
	})
	return strings.TrimSpace(b.String())
}

// LDJobPosting decodes the first application/ld+json JobPosting block on the page into v,
// returning false when the page carries no such block. Used by the HTML detail adapters
// (teamtailor, breezy) whose job pages server-render a schema.org JobPosting; each passes a
// struct selecting just the fields it needs. The JobPosting may sit at the block's top level,
// inside an array of nodes, or under a @graph wrapper (see JobPostingNode).
//
// Each block decodes into a copy of v's starting value, and only the accepted one is stored, so
// fields a rejected block decoded before its error never reach the result.
func LDJobPosting(root *html.Node, v any) bool {
	dst := reflect.ValueOf(v).Elem()
	start := reflect.New(dst.Type()).Elem()
	start.Set(dst)
	found := false
	Walk(root, func(n *html.Node) bool {
		if found {
			return false
		}
		if n.Type == html.ElementNode && n.Data == "script" &&
			Attr(n, "type") == "application/ld+json" {
			if msg, ok := JobPostingNode(flexjson.SanitizeControlChars([]byte(TextContent(n)))); ok {
				try := reflect.New(dst.Type())
				try.Elem().Set(start)
				if json.Unmarshal(msg, try.Interface()) == nil {
					dst.Set(try.Elem())
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

// LDJobPostings decodes EVERY schema.org JobPosting block on the page, for listing pages that
// inline multiple postings as separate ld+json blocks (e.g. a static careers page that renders
// each vacancy's JobPosting alongside it). Unlike LDJobPosting (first block only) it walks all
// ld+json scripts and returns each posting's raw JSON so a multi-job adapter maps every one.
func LDJobPostings(root *html.Node) []json.RawMessage {
	var out []json.RawMessage
	Walk(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "script" &&
			Attr(n, "type") == "application/ld+json" {
			out = append(out, JobPostingNodes(flexjson.SanitizeControlChars([]byte(TextContent(n))))...)
		}
		return true
	})
	return out
}

// JobPostingNode finds the first schema.org JobPosting node inside one ld+json block, whatever
// its top-level shape (see JobPostingNodes). It returns that node's raw JSON so the caller
// decodes just the fields it needs, or ok=false when the block carries no JobPosting.
func JobPostingNode(raw []byte) (json.RawMessage, bool) {
	nodes := JobPostingNodes(raw)
	if len(nodes) == 0 {
		return nil, false
	}
	return nodes[0], true
}

// JobPostingNodes returns every schema.org JobPosting node inside one ld+json block, whatever
// its top-level shape: a bare JobPosting object, an array of nodes ([{...}, ...], as Langford
// emits), or a graph wrapper ({"@graph":[...]}). Most pages carry one, but a listing block may
// inline several — so this returns all and JobPostingNode takes the first.
func JobPostingNodes(raw []byte) []json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var nodes []json.RawMessage
		if json.Unmarshal(trimmed, &nodes) != nil {
			return nil
		}
		return filterJobPostings(nodes)
	}
	if isJobPosting(trimmed) {
		return []json.RawMessage{trimmed}
	}
	// Not a bare JobPosting object → it may be a @graph wrapper listing the page's nodes, or a
	// WebPage whose mainEntity is the posting (AcademicTransfer).
	var wrapper struct {
		Graph      []json.RawMessage `json:"@graph"`
		MainEntity json.RawMessage   `json:"mainEntity"`
	}
	if json.Unmarshal(trimmed, &wrapper) != nil {
		return nil
	}
	if postings := filterJobPostings(wrapper.Graph); len(postings) > 0 {
		return postings
	}
	if len(wrapper.MainEntity) > 0 && isJobPosting(wrapper.MainEntity) {
		return []json.RawMessage{wrapper.MainEntity}
	}
	return nil
}

// filterJobPostings returns the JobPosting nodes among a list of ld+json nodes, in order.
func filterJobPostings(nodes []json.RawMessage) []json.RawMessage {
	var out []json.RawMessage
	for _, n := range nodes {
		if isJobPosting(n) {
			out = append(out, n)
		}
	}
	return out
}

// isJobPosting reports whether a raw ld+json node is a schema.org JobPosting.
func isJobPosting(raw json.RawMessage) bool {
	var probe struct {
		Type string `json:"@type"`
	}
	return json.Unmarshal(raw, &probe) == nil && strings.EqualFold(probe.Type, "JobPosting")
}
