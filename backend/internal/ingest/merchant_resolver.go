package ingest

import (
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type merchantEntry struct {
	ref      MerchantRef
	normName string
	host     string
	aliases  []string
}

type MerchantResolver struct {
	entries []merchantEntry
}

type ResolvedMerchant struct {
	MerchantID *uuid.UUID
	Name       string
	Category   *string
	SiteURL    string
	KnownHosts []string
}

var knownMerchantAliases = []struct {
	canonical string
	aliases   []string
	hosts     []string
}{
	{
		canonical: "Яндекс Лавка",
		aliases:   []string{"яндекс лавка", "яндекс лавке", "яндекс лавку", "яндекс лавки", "яндекс.лавка", "yandex lavka", "lavka", "лавка", "лавке", "лавку", "лавки"},
		hosts:     []string{"lavka.yandex.ru"},
	},
	{
		canonical: "Купер",
		aliases:   []string{"купер", "купере", "купера", "сбермаркет", "сбермаркете", "kuper", "sbermarket"},
		hosts:     []string{"kuper.ru", "web.kuper.ru", "sbermarket.ru"},
	},
	{
		canonical: "ВкусВилл",
		aliases:   []string{"вкусвилл", "вкусвилле", "вкусвилла", "vkusvill"},
		hosts:     []string{"vkusvill.ru"},
	},
	{
		canonical: "Самокат",
		aliases:   []string{"самокат", "самокате", "самоката", "samokat"},
		hosts:     []string{"samokat.ru"},
	},
	{
		canonical: "Магнит",
		aliases:   []string{"магнит", "магните", "магнита", "магнит экспресс", "магнит доставка", "магнит косметик", "магнит гипер", "магнит мигом", "м.косметик", "м косметик", "magnit"},
		hosts:     []string{"magnit.ru", "dostavka.magnit.ru"},
	},
	{
		canonical: "Пятёрочка",
		aliases:   []string{"пятерочка", "пятерочке", "пятерочки", "пятерочку", "5ka", "pyaterochka"},
		hosts:     []string{"5ka.ru"},
	},
	{
		canonical: "Ozon",
		aliases:   []string{"ozon", "озон", "озоне", "озона"},
		hosts:     []string{"ozon.ru"},
	},
	{
		canonical: "Wildberries",
		aliases:   []string{"wildberries", "вайлдберриз", "валдберис", "вб", "wb"},
		hosts:     []string{"wildberries.ru"},
	},
	{
		canonical: "Яндекс Еда",
		aliases:   []string{"яндекс еда", "яндекс еде", "яндекс еды", "yandex eda", "деливери", "delivery club"},
		hosts:     []string{"eda.yandex.ru", "market-delivery.yandex.ru"},
	},
	{
		canonical: "Яндекс Маркет",
		aliases:   []string{"яндекс маркет", "яндекс маркете", "яндекс маркета", "yandex market"},
		hosts:     []string{"market.yandex.ru"},
	},
	{
		canonical: "Лента",
		aliases:   []string{"лента", "ленте", "ленту", "лента онлайн", "lenta"},
		hosts:     []string{"lenta.com"},
	},
	{
		canonical: "Перекрёсток",
		aliases:   []string{"перекресток", "перекрестке", "перекрестка", "perekrestok", "vprok"},
		hosts:     []string{"perekrestok.ru", "vprok.ru"},
	},
	{
		canonical: "Дикси",
		aliases:   []string{"дикси", "dixy"},
		hosts:     []string{"dixy.ru"},
	},
	{
		canonical: "Ашан",
		aliases:   []string{"ашан", "ашане", "ашана", "auchan"},
		hosts:     []string{"auchan.ru"},
	},
}

func NewMerchantResolver(merchants []MerchantRef) *MerchantResolver {
	entries := make([]merchantEntry, 0, len(merchants))
	for i := range merchants {
		m := merchants[i]
		normName := foldSearch(m.Name)
		host := hostName(m.SiteURL)
		entries = append(entries, merchantEntry{
			ref:      m,
			normName: normName,
			host:     host,
			aliases:  buildAliasesForMerchant(normName, host),
		})
	}
	return &MerchantResolver{entries: entries}
}

func (r *MerchantResolver) Resolve(localText, fullText string, links []string, defaults SourceDefaults) (ResolvedMerchant, bool) {
	if resolved, ok := r.matchByText(localText); ok {
		return resolved, true
	}
	if resolved, ok := r.matchByLinks(links); ok {
		return resolved, true
	}
	if resolved, ok := r.matchByText(fullText); ok {
		return resolved, true
	}
	if defaults.DefaultMerchantName != "" {
		if resolved, ok := r.matchByText(defaults.DefaultMerchantName); ok {
			return resolved, true
		}
		for _, alias := range defaults.MerchantAliases {
			if resolved, ok := r.matchByText(alias); ok {
				return resolved, true
			}
		}
		return ResolvedMerchant{
			Name:       strings.TrimSpace(defaults.DefaultMerchantName),
			KnownHosts: knownHostsForName(defaults.DefaultMerchantName),
		}, true
	}
	if name := detectKnownMerchantName(localText, links, fullText); name != "" {
		return ResolvedMerchant{
			Name:       name,
			KnownHosts: knownHostsForName(name),
		}, true
	}
	return ResolvedMerchant{}, false
}

func (r *MerchantResolver) matchByText(text string) (ResolvedMerchant, bool) {
	norm := foldSearch(text)
	if norm == "" {
		return ResolvedMerchant{}, false
	}

	bestIdx := -1
	bestScore := 0
	for i := range r.entries {
		entry := &r.entries[i]
		if entry.normName != "" && containsAlias(norm, entry.normName) {
			score := len([]rune(entry.normName)) + 100
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if score := bestAliasScore(norm, entry.aliases); score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return ResolvedMerchant{}, false
	}
	return resolvedFromRef(r.entries[bestIdx].ref, r.entries[bestIdx].host), true
}

func (r *MerchantResolver) matchByLinks(links []string) (ResolvedMerchant, bool) {
	for _, raw := range links {
		h := hostName(raw)
		if h == "" {
			continue
		}
		for i := range r.entries {
			entry := &r.entries[i]
			if entry.host != "" && (h == entry.host || strings.HasSuffix(h, "."+entry.host)) {
				return resolvedFromRef(entry.ref, entry.host), true
			}
			for _, known := range knownMerchantAliases {
				if matchesKnownHost(h, known.hosts) && matchesKnownCanonical(entry, known.canonical, known.aliases) {
					return resolvedFromRef(entry.ref, entry.host), true
				}
			}
		}
	}
	return ResolvedMerchant{}, false
}

func detectKnownMerchantName(localText string, links []string, fullText string) string {
	if name := matchKnownInText(localText); name != "" {
		return name
	}
	for _, raw := range links {
		h := hostName(raw)
		for _, known := range knownMerchantAliases {
			if matchesKnownHost(h, known.hosts) {
				return known.canonical
			}
		}
	}
	return matchKnownInText(fullText)
}

func matchKnownInText(text string) string {
	norm := foldSearch(text)
	if norm == "" {
		return ""
	}
	bestName := ""
	bestScore := 0
	for _, known := range knownMerchantAliases {
		if score := bestAliasScore(norm, known.aliases); score > bestScore {
			bestScore = score
			bestName = known.canonical
		}
	}
	return bestName
}

func bestAliasScore(normText string, aliases []string) int {
	best := 0
	for _, alias := range aliases {
		if containsAlias(normText, alias) {
			if l := len([]rune(alias)); l > best {
				best = l
			}
		}
	}
	return best
}

func resolvedFromRef(m MerchantRef, siteHost string) ResolvedMerchant {
	id := m.ID
	hosts := knownHostsForName(m.Name)
	if siteHost != "" && !slices.Contains(hosts, siteHost) {
		hosts = append(hosts, siteHost)
	}
	return ResolvedMerchant{
		MerchantID: &id,
		Name:       m.Name,
		Category:   m.Category,
		SiteURL:    m.SiteURL,
		KnownHosts: hosts,
	}
}

func knownHostsForName(name string) []string {
	norm := foldSearch(name)
	for _, known := range knownMerchantAliases {
		if norm == foldSearch(known.canonical) || slices.Contains(known.aliases, norm) {
			return append([]string(nil), known.hosts...)
		}
	}
	return nil
}

func MatchesMerchantHost(rawURL string, merchant ResolvedMerchant) bool {
	h := hostName(rawURL)
	if h == "" {
		return false
	}
	if siteHost := hostName(merchant.SiteURL); siteHost != "" {
		if h == siteHost || strings.HasSuffix(h, "."+siteHost) {
			return true
		}
	}
	return matchesKnownHost(h, merchant.KnownHosts)
}

func buildAliasesForMerchant(normName, host string) []string {
	aliases := make([]string, 0, 8)
	for _, known := range knownMerchantAliases {
		canonNorm := foldSearch(known.canonical)
		matched := normName == canonNorm || containsAlias(normName, canonNorm) || matchesKnownHost(host, known.hosts) || slices.Contains(known.aliases, normName)
		if matched {
			aliases = append(aliases, known.aliases...)
		}
	}
	return aliases
}

func matchesKnownCanonical(entry *merchantEntry, canonical string, aliases []string) bool {
	return entry.normName == foldSearch(canonical) || slices.Contains(aliases, entry.normName)
}

func matchesKnownHost(host string, knownHosts []string) bool {
	if host == "" {
		return false
	}
	for _, kh := range knownHosts {
		if host == kh || strings.HasSuffix(host, "."+kh) {
			return true
		}
	}
	return false
}

func containsAlias(haystack, needle string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	idx := 0
	for {
		pos := strings.Index(haystack[idx:], needle)
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + len(needle)
		leftOK := start == 0 || !isWordChar(haystack[:start], true)
		rightOK := end == len(haystack) || !isWordChar(haystack[end:], false)
		if leftOK && rightOK {
			return true
		}
		idx = start + 1
	}
}

func isWordChar(s string, last bool) bool {
	var r rune
	if last {
		runes := []rune(s)
		r = runes[len(runes)-1]
	} else {
		for _, ch := range s {
			r = ch
			break
		}
	}
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 'а' && r <= 'я') || r == 'ё'
}

func foldSearch(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ё", "е")
}

func hostName(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	return strings.TrimPrefix(host, "www.")
}
