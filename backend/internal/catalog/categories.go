package catalog

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type CategoryEntry struct {
	ID      string
	Slug    string
	Title   string
	Aliases []string
}

var knownCategories = []CategoryEntry{
	{ID: "category:food", Slug: "food", Title: "Еда и продукты", Aliases: []string{"доставка еды", "продукты", "еда"}},
	{ID: "category:marketplaces", Slug: "marketplaces", Title: "Маркетплейсы", Aliases: []string{"магазины", "маркетплейс"}},
	{ID: "category:clothing", Slug: "clothing", Title: "Одежда", Aliases: []string{"обувь", "мода", "одежда"}},
	{ID: "category:subscriptions", Slug: "subscriptions", Title: "Подписки", Aliases: []string{"книги", "сервисы", "подписки"}},
	{ID: "category:travel", Slug: "travel", Title: "Путешествия", Aliases: []string{"отели", "туры", "авиабилеты", "путешествия"}},
	{ID: "category:free", Slug: "free", Title: "Бесплатно", Aliases: []string{"гранты", "free", "бесплатно"}},
	{ID: "category:free-cloud", Slug: "free/cloud", Title: "Облака и VPS", Aliases: []string{"облако", "облака", "серверы", "vps", "cloud"}},
	{ID: "category:free-ai", Slug: "free/ai", Title: "ИИ-модели и API", Aliases: []string{"нейросети", "ии", "ai", "llm"}},
	{ID: "category:free-hosting", Slug: "free/hosting", Title: "Хостинг", Aliases: []string{"домены", "cdn", "хостинг", "hosting"}},
	{ID: "category:free-tools", Slug: "free/tools", Title: "Инструменты", Aliases: []string{"инструменты", "tools"}},
	{ID: "category:free-students", Slug: "free/students", Title: "Студентам", Aliases: []string{"учёба", "студентам", "students"}},
}

var categoryTitleMap = func() map[string]string {
	m := make(map[string]string, len(knownCategories))
	for _, cat := range knownCategories {
		m[cat.Slug] = cat.Title
	}
	return m
}()

var ruMultiPhonetic = [][2]string{
	{"кс", "x"},
	{"щ", "shch"},
	{"ш", "sh"},
	{"ч", "ch"},
	{"ж", "zh"},
	{"ю", "yu"},
	{"я", "ya"},
	{"х", "kh"},
	{"ц", "ts"},
}

var ruSinglePhonetic = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'ы': "y", 'э': "e", 'ъ': "", 'ь': "",
}

// CategoryTitle returns the display label for a category slug.
func CategoryTitle(slug string) string {
	trimmed := strings.TrimSpace(slug)
	if trimmed == "" || trimmed == "other" {
		return "Другое"
	}
	if title, ok := categoryTitleMap[trimmed]; ok {
		return title
	}
	return trimmed
}

// NormalizeSearchText folds case and maps 'ё' to 'е' for consistent RU/EN search.
func NormalizeSearchText(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "ё", "е")
}

// SearchPhonetic transliterates Russian Cyrillic to match Latin merchant and promo names.
func SearchPhonetic(value string) string {
	out := strings.ReplaceAll(NormalizeSearchText(value), "ks", "x")
	for _, pair := range ruMultiPhonetic {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	var b strings.Builder
	b.Grow(len(out))
	for _, r := range out {
		if mapped, ok := ruSinglePhonetic[r]; ok {
			b.WriteString(mapped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func textMatchesQuery(candidate, query string) bool {
	qNorm := NormalizeSearchText(query)
	if qNorm == "" {
		return false
	}
	cNorm := NormalizeSearchText(candidate)
	if strings.Contains(cNorm, qNorm) {
		return true
	}
	qPhonetic := SearchPhonetic(qNorm)
	return qPhonetic != "" && strings.Contains(SearchPhonetic(cNorm), qPhonetic)
}

// MatchCategories returns known catalog categories matching the query.
func MatchCategories(query string) []CategoryEntry {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	var matched []CategoryEntry
	for _, cat := range knownCategories {
		if textMatchesQuery(cat.Title, query) || textMatchesQuery(cat.Slug, query) {
			matched = append(matched, cat)
			continue
		}
		for _, alias := range cat.Aliases {
			if textMatchesQuery(alias, query) {
				matched = append(matched, cat)
				break
			}
		}
	}
	return matched
}

// MatchedCategorySlugs returns matched category slugs for SQL search filtering.
func MatchedCategorySlugs(query string) []string {
	entries := MatchCategories(query)
	if len(entries) == 0 {
		return nil
	}
	slugs := make([]string, len(entries))
	for i, entry := range entries {
		slugs[i] = entry.Slug
	}
	return slugs
}

type MerchantNameID struct {
	ID   uuid.UUID
	Name string
}

// FindTypoSuggestion suggests the closest merchant name for a misspelled query.
func FindTypoSuggestion(query string, merchants []MerchantNameID) *DidYouMean {
	qNorm := NormalizeSearchText(query)
	if utf8.RuneCountInString(qNorm) < 3 {
		return nil
	}
	qLat := SearchPhonetic(qNorm)

	var (
		best         *DidYouMean
		bestDistance int
	)
	for _, m := range merchants {
		nameNorm := NormalizeSearchText(m.Name)
		slugStr := m.ID.String()
		candidates := make([][2]string, 0, 8)
		candidates = append(candidates, [2]string{qNorm, nameNorm})
		if qLat != "" {
			candidates = append(candidates, [2]string{qLat, SearchPhonetic(nameNorm)})
		}
		for word := range strings.FieldsFuncSeq(nameNorm, func(r rune) bool { return r == ' ' || r == '-' }) {
			if utf8.RuneCountInString(word) < 3 {
				continue
			}
			candidates = append(candidates, [2]string{qNorm, word})
			if qLat != "" {
				candidates = append(candidates, [2]string{qLat, SearchPhonetic(word)})
			}
		}
		for _, pair := range candidates {
			maxLen := max(utf8.RuneCountInString(pair[0]), utf8.RuneCountInString(pair[1]))
			threshold := min(3, max(1, (maxLen*4)/10))
			dist := levenshteinRunes(pair[0], pair[1])
			if dist <= threshold && (best == nil || dist < bestDistance) {
				bestDistance = dist
				best = &DidYouMean{
					MerchantID: m.ID,
					Name:       m.Name,
					Slug:       slugStr,
				}
			}
		}
	}
	return best
}

func levenshteinRunes(leftStr, rightStr string) int {
	left := []rune(leftStr)
	right := []rune(rightStr)
	if len(left) == 0 {
		return len(right)
	}
	if len(right) == 0 {
		return len(left)
	}

	prev := make([]int, len(right)+1)
	for j := range len(right) + 1 {
		prev[j] = j
	}
	for i := 1; i <= len(left); i++ {
		curr := make([]int, len(right)+1)
		curr[0] = i
		for j := 1; j <= len(right); j++ {
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev = curr
	}
	return prev[len(right)]
}
