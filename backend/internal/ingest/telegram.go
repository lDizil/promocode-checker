package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	defaultTelegramBaseURL = "https://t.me"
	defaultMaxPages        = 1
	maxAllowedPages        = 10
	defaultMaxItems        = 30
)

var telegramHandlePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,64}$`)

type TelegramWebAdapter struct {
	fetcher *HTTPFetcher
	baseURL string
	now     func() time.Time
}

func NewTelegramWebAdapter(fetcher *HTTPFetcher, baseURL string) *TelegramWebAdapter {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultTelegramBaseURL
	}
	return &TelegramWebAdapter{
		fetcher: fetcher,
		baseURL: base,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (a *TelegramWebAdapter) Kind() AdapterKind {
	return AdapterTelegramChannel
}

func (a *TelegramWebAdapter) Collect(ctx context.Context, src SourceConfig, state SourceState) (CollectResult, error) {
	channel, err := NormalizeTelegramChannel(src.Key, src.URL)
	if err != nil {
		return CollectResult{Source: src, Status: CollectStatusError}, err
	}

	maxPages, maxItems := resolveTelegramLimits(src)
	lastCursorNum := parsePositiveInt64(state.LastCursor)
	seenAt := a.now()

	collected, page0Items, maxCursorNum, blockedReason, err := a.collectPages(ctx, src, channel, maxPages, maxItems, lastCursorNum, seenAt)
	if err != nil {
		return CollectResult{Source: src, Status: CollectStatusError}, err
	}
	if blockedReason != "" {
		return CollectResult{
			Source:      src,
			Status:      CollectStatusBlocked,
			BlockReason: blockedReason,
		}, nil
	}

	collected = sortAndCapTelegramItems(collected, maxItems)
	snapshot := buildTelegramSnapshot(sortAndCapTelegramItems(page0Items, maxItems), maxCursorNum, state.LastCursor)
	status := CollectStatusOK
	if state.LastChangeHash != nil && *state.LastChangeHash == snapshot.ContentHash {
		status = CollectStatusUnchanged
	}

	return CollectResult{
		Source:   src,
		Status:   status,
		Items:    collected,
		Snapshot: snapshot,
	}, nil
}

func resolveTelegramLimits(src SourceConfig) (maxPages, maxItems int) {
	maxPages = src.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	if maxPages > maxAllowedPages {
		maxPages = maxAllowedPages
	}
	maxItems = src.MaxItems
	if maxItems <= 0 {
		maxItems = defaultMaxItems
	}
	return maxPages, maxItems
}

func (a *TelegramWebAdapter) collectPages(
	ctx context.Context,
	src SourceConfig,
	channel string,
	maxPages, maxItems int,
	lastCursorNum int64,
	seenAt time.Time,
) (collected, page0Items []RawItem, maxCursorNum int64, blockedReason string, err error) {
	var (
		nextBefore   string
		channelTitle string
	)
	for page := range maxPages {
		parsed, block, fetchErr := a.fetchTelegramPage(ctx, channel, nextBefore, page == 0, seenAt)
		if fetchErr != nil {
			return nil, nil, 0, "", fetchErr
		}
		if block != "" {
			return nil, nil, 0, block, nil
		}
		if channelTitle == "" {
			channelTitle = parsed.ChannelTitle
		}

		pageStart := len(collected)
		minPagePostID := appendTelegramPageItems(&collected, src, channel, channelTitle, parsed.Messages, seenAt, &maxCursorNum)
		if page == 0 {
			page0Items = append([]RawItem(nil), collected[pageStart:]...)
		}
		if len(collected) >= maxItems || parsed.PrevBefore == "" {
			break
		}
		if lastCursorNum > 0 && minPagePostID > 0 && minPagePostID <= lastCursorNum {
			break
		}
		nextBefore = parsed.PrevBefore
	}
	return collected, page0Items, maxCursorNum, "", nil
}

func (a *TelegramWebAdapter) fetchTelegramPage(
	ctx context.Context,
	channel, before string,
	isFirst bool,
	seenAt time.Time,
) (TelegramPreviewPage, string, error) {
	targetURL := fmt.Sprintf("%s/s/%s", a.baseURL, channel)
	if before != "" {
		targetURL += "?before=" + url.QueryEscape(before)
	}
	resp, err := a.fetcher.Fetch(ctx, targetURL)
	if err != nil {
		return TelegramPreviewPage{}, "", err
	}
	if resp.Blocked {
		return TelegramPreviewPage{}, resp.BlockReason, nil
	}
	parsed, err := ParseTelegramPreviewHTML(resp.Body, channel, seenAt)
	if err != nil {
		return TelegramPreviewPage{}, "", err
	}
	if isFirst && !parsed.HasChannelMarker && len(parsed.Messages) == 0 {
		return TelegramPreviewPage{}, "telegram_preview_unavailable", nil
	}
	return parsed, "", nil
}

func appendTelegramPageItems(
	collected *[]RawItem,
	src SourceConfig,
	channel, channelTitle string,
	messages []TelegramMessage,
	seenAt time.Time,
	maxCursorNum *int64,
) int64 {
	var minPagePostID int64
	for _, msg := range messages {
		if msg.PostID > 0 && (minPagePostID == 0 || msg.PostID < minPagePostID) {
			minPagePostID = msg.PostID
		}
		if msg.PostID > *maxCursorNum {
			*maxCursorNum = msg.PostID
		}
		*collected = append(*collected, toTelegramRawItem(src, channel, channelTitle, msg, seenAt))
	}
	return minPagePostID
}

func sortAndCapTelegramItems(collected []RawItem, maxItems int) []RawItem {
	slices.SortFunc(collected, func(left, right RawItem) int {
		leftID := parsePositiveInt64(&left.Cursor)
		rightID := parsePositiveInt64(&right.Cursor)
		if leftID != rightID {
			return cmpInt64(leftID, rightID)
		}
		return strings.Compare(left.ExternalID, right.ExternalID)
	})
	if len(collected) > maxItems {
		return collected[len(collected)-maxItems:]
	}
	return collected
}

func NormalizeTelegramChannel(key, rawURL string) (string, error) {
	candidate := strings.TrimSpace(key)
	if candidate == "" {
		candidate = strings.TrimSpace(rawURL)
	}
	candidate = strings.TrimPrefix(candidate, "@")
	if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
		parsed, err := url.Parse(candidate)
		if err == nil {
			parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
			if len(parts) >= 2 && parts[0] == "s" {
				candidate = parts[1]
			} else if len(parts) >= 1 && parts[0] != "" {
				candidate = parts[0]
			}
		}
	}
	candidate = strings.Trim(strings.TrimPrefix(candidate, "@"), "/")
	if !telegramHandlePattern.MatchString(candidate) {
		return "", fmt.Errorf("invalid telegram channel handle %q", candidate)
	}
	return candidate, nil
}

type TelegramMessage struct {
	PostID      int64
	PostRef     string
	URL         string
	Text        string
	CodeHints   []string
	Links       []string
	PublishedAt *time.Time
}

type TelegramPreviewPage struct {
	ChannelTitle     string
	HasChannelMarker bool
	PrevBefore       string
	Messages         []TelegramMessage
}

func ParseTelegramPreviewHTML(body []byte, expectedChannel string, _ time.Time) (TelegramPreviewPage, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return TelegramPreviewPage{}, fmt.Errorf("parse telegram html: %w", err)
	}

	var page TelegramPreviewPage
	walkHTML(doc, func(n *html.Node) bool {
		return visitTelegramPageNode(&page, n, expectedChannel)
	})
	return page, nil
}

func visitTelegramPageNode(page *TelegramPreviewPage, n *html.Node, expectedChannel string) bool {
	if n.Type != html.ElementNode {
		return true
	}
	if n.Data == "meta" && attrVal(n, "property") == "og:title" {
		if title := strings.TrimSpace(attrVal(n, "content")); title != "" {
			page.ChannelTitle = title
		}
	}
	if n.Data == "link" && attrVal(n, "rel") == "prev" {
		if before := extractBeforeParam(attrVal(n, "href")); before != "" {
			page.PrevBefore = before
		}
	}
	if hasClass(n, "tgme_channel_info") || hasClass(n, "tgme_channel_info_header") {
		page.HasChannelMarker = true
	}
	if hasClass(n, "tme_messages_more") && page.PrevBefore == "" {
		if before := strings.TrimSpace(attrVal(n, "data-before")); before != "" {
			page.PrevBefore = before
		}
	}
	if hasClass(n, "tgme_widget_message") {
		page.HasChannelMarker = true
		if msg, ok := parseTelegramMessageNode(n, expectedChannel); ok {
			page.Messages = append(page.Messages, msg)
		}
		return false
	}
	return true
}

func parseTelegramMessageNode(root *html.Node, expectedChannel string) (TelegramMessage, bool) {
	dataPost := strings.TrimSpace(attrVal(root, "data-post"))
	if dataPost == "" {
		return TelegramMessage{}, false
	}

	parts := strings.SplitN(dataPost, "/", 2)
	channel := parts[0]
	var postID int64
	if len(parts) == 2 {
		postID, _ = strconv.ParseInt(parts[1], 10, 64)
	}
	if expectedChannel != "" && !strings.EqualFold(channel, expectedChannel) {
		return TelegramMessage{}, false
	}

	msg := TelegramMessage{
		PostID:  postID,
		PostRef: dataPost,
		URL:     "https://t.me/" + dataPost,
	}

	var textFound bool
	walkHTML(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if hasClass(n, "tgme_widget_message_reply") {
			return false
		}
		if !textFound && hasClass(n, "tgme_widget_message_text") {
			textFound = true
			msg.Text, msg.CodeHints, msg.Links = extractTelegramMessageContent(n)
			return false
		}
		if hasClass(n, "tgme_widget_message_date") {
			if href := strings.TrimSpace(attrVal(n, "href")); href != "" {
				msg.URL = href
			}
			if dt := findTimeDatetime(n); dt != nil {
				msg.PublishedAt = dt
			}
		}
		return true
	})

	if strings.TrimSpace(msg.Text) == "" {
		return TelegramMessage{}, false
	}
	return msg, true
}

func extractTelegramMessageContent(textRoot *html.Node) (text string, codeHints, links []string) {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			buf.WriteString(n.Data)
			return
		case html.ElementNode:
		default:
			return
		}

		switch n.Data {
		case "br":
			buf.WriteByte('\n')
			return
		case "code", "pre":
			codeText := strings.TrimSpace(collectPlainText(n))
			if codeText != "" {
				codeHints = append(codeHints, codeText)
			}
			buf.WriteString(codeText)
			return
		case "a":
			if href := strings.TrimSpace(attrVal(n, "href")); href != "" {
				links = append(links, href)
			}
		case "blockquote", "p":
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}

		if n.Data == "blockquote" || n.Data == "p" {
			buf.WriteByte('\n')
		}
	}

	for c := textRoot.FirstChild; c != nil; c = c.NextSibling {
		walk(c)
	}
	return normalizeMultilineText(buf.String()), codeHints, links
}

func toTelegramRawItem(src SourceConfig, channel, channelTitle string, msg TelegramMessage, seenAt time.Time) RawItem {
	name := strings.TrimSpace(src.DisplayName)
	if name == "" {
		if channelTitle != "" {
			name = channelTitle
		} else {
			name = "@" + channel
		}
	}
	sourceKind := src.SourceKind
	if sourceKind == "" {
		if src.Defaults.IsOfficial {
			sourceKind = SourceKindOfficialPage
		} else {
			sourceKind = SourceKindPartnerChannel
		}
	}

	extID := fmt.Sprintf("msg_%d", msg.PostID)
	if msg.PostID <= 0 {
		extID = "post_" + shortHash(msg.PostRef)
	}

	cursor := ""
	if msg.PostID > 0 {
		cursor = strconv.FormatInt(msg.PostID, 10)
	}

	return RawItem{
		SourceAdapter: AdapterTelegramChannel,
		SourceKind:    sourceKind,
		SourceKey:     channel,
		SourceName:    name,
		ExternalID:    extID,
		Cursor:        cursor,
		URL:           msg.URL,
		Text:          msg.Text,
		CodeHints:     msg.CodeHints,
		Links:         msg.Links,
		PublishedAt:   msg.PublishedAt,
		SeenAt:        seenAt,
		Defaults:      src.Defaults,
	}
}

func buildTelegramSnapshot(items []RawItem, maxCursor int64, prevCursor *string) *PageSnapshot {
	h := sha256.New()
	for i := range items {
		it := &items[i]
		h.Write([]byte(it.ExternalID))
		h.Write([]byte("\x00"))
		h.Write([]byte(it.Text))
		h.Write([]byte("\n"))
	}
	cursorStr := ""
	prevNum := parsePositiveInt64(prevCursor)
	if maxCursor > prevNum {
		cursorStr = strconv.FormatInt(maxCursor, 10)
	} else if prevCursor != nil {
		cursorStr = *prevCursor
	}
	return &PageSnapshot{
		ContentHash: hex.EncodeToString(h.Sum(nil)),
		MaxCursor:   cursorStr,
	}
}

func findTimeDatetime(root *html.Node) *time.Time {
	var parsed *time.Time
	walkHTML(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "time" {
			raw := strings.TrimSpace(attrVal(n, "datetime"))
			if raw != "" {
				if ts, err := time.Parse(time.RFC3339, raw); err == nil {
					utc := ts.UTC()
					parsed = &utc
					return false
				}
			}
		}
		return true
	})
	return parsed
}

func extractBeforeParam(rawHref string) string {
	u, err := url.Parse(rawHref)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Query().Get("before"))
}

func parsePositiveInt64(v *string) int64 {
	if v == nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(*v), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func cmpInt64(a, b int64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}
