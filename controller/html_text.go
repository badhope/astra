package controller

import (
	"strings"

	xhtml "golang.org/x/net/html"
)

// astraHTMLToText converts an HTML fragment to plain text using the WHATWG HTML
// tokenizer (golang.org/x/net/html) instead of regex tag stripping. Script
// and style contents are skipped, tags become word boundaries, entities are
// decoded by the tokenizer, and whitespace is collapsed.
func astraHTMLToText(input string) string {
	z := xhtml.NewTokenizer(strings.NewReader(input))
	var b strings.Builder
	b.Grow(len(input))
	skipTag := ""
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			break
		}
		switch tt {
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if tt == xhtml.StartTagToken && (tag == "script" || tag == "style" || tag == "template") {
				skipTag = tag
			}
			b.WriteByte(' ')
		case xhtml.EndTagToken:
			name, _ := z.TagName()
			if skipTag == string(name) {
				skipTag = ""
			}
			b.WriteByte(' ')
		case xhtml.TextToken:
			if skipTag == "" {
				b.Write(z.Text())
				b.WriteByte(' ')
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// astraHTMLNodeText extracts visible text from a parsed DOM node.
func astraHTMLNodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(node *xhtml.Node) {
		if node == nil {
			return
		}
		if node.Type == xhtml.ElementNode && (node.Data == "script" || node.Data == "style" || node.Data == "template") {
			return
		}
		if node.Type == xhtml.TextNode {
			b.WriteString(node.Data)
			b.WriteByte(' ')
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func astraHTMLNodeAttr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func astraHTMLHasClass(n *xhtml.Node, class string) bool {
	for _, f := range strings.Fields(astraHTMLNodeAttr(n, "class")) {
		if f == class {
			return true
		}
	}
	return false
}
