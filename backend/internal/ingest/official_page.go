package ingest

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type OfficialPageAdapter struct {
	fetcher *HTTPFetcher
	now     func() time.Time
}

func NewOfficialPageAdapter(fetcher *HTTPFetcher) *OfficialPageAdapter {
	return &OfficialPageAdapter{
		fetcher: fetcher,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (a *OfficialPageAdapter) Kind() AdapterKind {
	return AdapterOfficialPage
}

func (a *OfficialPageAdapter) Collect(ctx context.Context, src SourceConfig, state SourceState) (CollectResult, error) {
	if _, err := ValidateHTTPURL(src.URL); err != nil {
		return CollectResult{Source: src, Status: CollectStatusError}, err
	}

	resp, err := a.fetcher.Fetch(ctx, src.URL)
	if err != nil {
		return CollectResult{Source: src, Status: CollectStatusError}, err
	}
	if resp.Blocked {
		return CollectResult{
			Source:      src,
			Status:      CollectStatusBlocked,
			BlockReason: resp.BlockReason,
		}, nil
	}

	seenAt := a.now()
	parsed, err := ParseOfficialPage(resp.Body, resp.ContentType)
	if err != nil {
		return CollectResult{Source: src, Status: CollectStatusError}, err
	}

	snapshot := &PageSnapshot{
		ContentHash:      parsed.ContentHash,
		Excerpt:          truncateRunes(normalizeWhitespaceBlock(parsed.NormalizedText), maxExcerptRunes),
		SnapshotComplete: parsed.NormalizedText != "",
	}

	status := CollectStatusOK
	if state.LastChangeHash != nil && *state.LastChangeHash == parsed.ContentHash {
		status = CollectStatusUnchanged
	}

	sourceKind := src.SourceKind
	if sourceKind == "" {
		sourceKind = SourceKindOfficialPage
	}
	name := strings.TrimSpace(src.DisplayName)
	if name == "" {
		name = parsed.Title
	}
	if name == "" {
		name = src.Key
	}

	var items []RawItem
	if parsed.NormalizedText != "" {
		items = append(items, RawItem{
			SourceAdapter: AdapterOfficialPage,
			SourceKind:    sourceKind,
			SourceKey:     src.Key,
			SourceName:    name,
			ExternalID:    "page",
			URL:           src.URL,
			TargetURL:     src.URL,
			Text:          parsed.NormalizedText,
			CodeHints:     parsed.CodeHints,
			Links:         parsed.Links,
			SeenAt:        seenAt,
			Defaults:      src.Defaults,
		})
	}

	return CollectResult{
		Source:   src,
		Status:   status,
		Items:    items,
		Snapshot: snapshot,
	}, nil
}

type ParsedOfficialPage struct {
	Title          string
	NormalizedText string
	ContentHash    string
	CodeHints      []string
	Links          []string
}

func ParseOfficialPage(body []byte, contentType string) (ParsedOfficialPage, error) {
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "text/markdown") || strings.Contains(lowerCT, "text/plain") {
		norm := normalizeMultilineText(string(body))
		return ParsedOfficialPage{
			NormalizedText: norm,
			ContentHash:    hashString(norm),
		}, nil
	}

	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ParsedOfficialPage{}, fmt.Errorf("parse official page html: %w", err)
	}

	p := &officialPageParser{}
	p.walk(doc, false)
	norm := normalizeMultilineText(p.buf.String())
	return ParsedOfficialPage{
		Title:          normalizeWhitespaceBlock(p.title),
		NormalizedText: norm,
		ContentHash:    hashString(norm),
		CodeHints:      p.codeHints,
		Links:          p.links,
	}, nil
}

type officialPageParser struct {
	title     string
	buf       strings.Builder
	codeHints []string
	links     []string
}

func (p *officialPageParser) walk(n *html.Node, inBody bool) {
	switch n.Type {
	case html.CommentNode:
		return
	case html.TextNode:
		if inBody {
			p.buf.WriteString(n.Data)
		}
		return
	case html.ElementNode:
		p.walkElement(n, inBody)
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, inBody)
		}
	}
}

func (p *officialPageParser) walkElement(n *html.Node, inBody bool) {
	if n.Data == "title" && p.title == "" {
		p.title = strings.TrimSpace(collectPlainText(n))
		return
	}
	if isIgnoredHTMLTag(n.Data) {
		return
	}
	if n.Data == "input" && strings.EqualFold(attrVal(n, "type"), "hidden") {
		return
	}

	nextBody := inBody || n.Data == "body"
	if nextBody {
		if handled := p.handleBodyTag(n); handled {
			return
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		p.walk(c, nextBody)
	}
	if nextBody && isBlockTag(n.Data) {
		p.buf.WriteByte('\n')
	}
}

func (p *officialPageParser) handleBodyTag(n *html.Node) bool {
	switch n.Data {
	case "br":
		p.buf.WriteByte('\n')
		return true
	case "code":
		codeText := strings.TrimSpace(collectPlainText(n))
		if codeText != "" {
			p.codeHints = append(p.codeHints, codeText)
		}
		p.buf.WriteString(codeText)
		return true
	case "a":
		if href := strings.TrimSpace(attrVal(n, "href")); strings.HasPrefix(href, "http") {
			p.links = append(p.links, href)
		}
	}
	if isBlockTag(n.Data) {
		p.buf.WriteByte('\n')
	}
	return false
}

func isIgnoredHTMLTag(tag string) bool {
	switch tag {
	case "head", "script", "style", "noscript", "svg", "template", "iframe":
		return true
	default:
		return false
	}
}

func isBlockTag(tag string) bool {
	switch tag {
	case "p", "div", "section", "article", "main", "li", "ul", "ol",
		"h1", "h2", "h3", "h4", "h5", "h6", "tr", "td", "th", "blockquote", "header", "footer":
		return true
	default:
		return false
	}
}
