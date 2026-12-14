package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func walkHTML(root *html.Node, visit func(*html.Node) bool) {
	if root == nil || !visit(root) {
		return
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		walkHTML(c, visit)
	}
}

func attrVal(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, cls string) bool {
	classAttr := attrVal(n, "class")
	if classAttr == "" {
		return false
	}
	return slices.Contains(strings.Fields(classAttr), cls)
}

func collectPlainText(n *html.Node) string {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			buf.WriteString(cur.Data)
			return
		}
		if cur.Type == html.ElementNode && cur.Data == "br" {
			buf.WriteByte(' ')
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return buf.String()
}

func normalizeMultilineText(raw string) string {
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		clean := strings.Join(strings.Fields(line), " ")
		if clean != "" {
			lines = append(lines, clean)
		}
	}
	return strings.Join(lines, "\n")
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
