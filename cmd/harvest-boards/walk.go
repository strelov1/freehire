package main

import "golang.org/x/net/html"

// walk visits root and its descendants depth-first, in document order. It is the one
// traversal behind every prober that reads a listing's HTML, in its own file for the same
// reason as firstSubmatch: it belongs to no single platform. A visitor that has found what it
// was looking for guards on it, which keeps the first match in document order.
func walk(root *html.Node, visit func(*html.Node)) {
	visit(root)
	for ch := root.FirstChild; ch != nil; ch = ch.NextSibling {
		walk(ch, visit)
	}
}
