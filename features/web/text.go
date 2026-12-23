package web

import (
	"io"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// textOf returns the title, the description and the text of an HTML page,
// without its menus. The description is often all that a page made by JavaScript
// has.
func textOf(page io.Reader) string {
	root, err := html.Parse(page)
	if err != nil {
		return unreachable
	}

	var raw strings.Builder

	for part := range root.Descendants() {
		if part.Data == "head" {
			write(&raw, part)
		}
	}

	write(&raw, contentOf(root))

	var lines []string

	for line := range strings.Lines(raw.String()) {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			lines = append(lines, line)
		}
	}

	if len(lines) == 0 {
		return "(The page has no text. It may need JavaScript.)"
	}

	return strings.Join(slices.Compact(lines), "\n")
}

// contentOf returns the main part of a page that marks one, or else all of it.
func contentOf(root *html.Node) *html.Node {
	body := root

	for part := range root.Descendants() {
		switch part.Data {
		case "main":
			return part
		case "body":
			body = part
		}
	}

	return body
}

// inArticle tells the header of an article, with its date and its author, from
// the header of the site.
func inArticle(node *html.Node) bool {
	for parent := range node.Ancestors() {
		if parent.Data == "article" {
			return true
		}
	}

	return false
}

func write(text *strings.Builder, node *html.Node) {
	if node.Type == html.TextNode {
		// A line break in the source is only a space in the page.
		text.WriteString(strings.Join(strings.FieldsFunc(node.Data, func(r rune) bool { return r == '\n' || r == '\r' }), " "))

		return
	}

	if node.Data == "header" && !inArticle(node) {
		return
	}

	switch node.Data {
	case "script", "style", "noscript", "template", "svg", "iframe", "nav", "footer", "aside", "button", "select":
		return
	case "meta":
		text.WriteString("\n" + description(node) + "\n")
	case "title", "p", "div", "section", "article", "header", "br", "li", "tr", "pre",
		"h1", "h2", "h3", "h4", "h5", "h6", "dt", "dd", "blockquote", "figcaption":
		text.WriteString("\n")
		defer text.WriteString("\n")
	case "td", "th":
		text.WriteString(" ")
	}

	for child := range node.ChildNodes() {
		write(text, child)
	}
}

func description(meta *html.Node) string {
	var name, content string

	for _, attribute := range meta.Attr {
		switch attribute.Key {
		case "name", "property":
			name = attribute.Val
		case "content":
			content = attribute.Val
		}
	}

	if name != "description" && name != "og:description" {
		return ""
	}

	return content
}
