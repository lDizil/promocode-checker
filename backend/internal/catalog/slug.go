package catalog

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

const maxMerchantSlugLen = 100

var (
	ErrMerchantSlugTaken = errors.New("merchant slug is already in use")

	merchantSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	slugNonAlnumPattern = regexp.MustCompile(`[^a-z0-9]+`)

	canonicalSlugsByName = map[string]string{
		"яндекс лавка": "yandex-lavka",
		"купер":        "kuper",
		"вкусвилл":     "vkusvill",
		"самокат":      "samokat",
		"магнит":       "magnit",
		"пятерочка":    "pyaterochka",
		"ozon":         "ozon",
		"wildberries":  "wildberries",
	}

	canonicalSlugsByHost = map[string]string{
		"lavka.yandex.ru": "yandex-lavka",
		"kuper.ru":        "kuper",
		"vkusvill.ru":     "vkusvill",
		"samokat.ru":      "samokat",
		"magnit.ru":       "magnit",
		"5ka.ru":          "pyaterochka",
		"ozon.ru":         "ozon",
		"wildberries.ru":  "wildberries",
	}
)

// NormalizeMerchantSlug validates an explicitly provided merchant slug.
// Empty/whitespace input clears the pointer so callers can fall back to automatic derivation.
func NormalizeMerchantSlug(dst **string) error {
	if *dst == nil {
		return nil
	}
	trimmed := strings.ToLower(strings.TrimSpace(**dst))
	if trimmed == "" {
		*dst = nil
		return nil
	}
	if len(trimmed) > maxMerchantSlugLen || !merchantSlugPattern.MatchString(trimmed) {
		return validationError("slug must contain only lowercase latin letters, digits, and single hyphens (max 100 chars)")
	}
	*dst = &trimmed
	return nil
}

// DeriveMerchantSlug computes a deterministic URL-safe slug from a merchant's name and site URL.
func DeriveMerchantSlug(name, siteURL string) string {
	normName := NormalizeSearchText(name)
	if canonical, ok := canonicalSlugsByName[normName]; ok {
		return canonical
	}
	host := extractNormalizedHost(siteURL)
	if canonical, ok := canonicalSlugsByHost[host]; ok {
		return canonical
	}
	if candidate := slugifyText(SearchPhonetic(name)); candidate != "" {
		return candidate
	}
	if host != "" {
		return slugifyText(host)
	}
	return ""
}

func extractNormalizedHost(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	return strings.TrimPrefix(host, "www.")
}

func slugifyText(input string) string {
	cleaned := slugNonAlnumPattern.ReplaceAllString(strings.ToLower(input), "-")
	cleaned = strings.Trim(cleaned, "-")
	if len(cleaned) > 80 {
		cleaned = strings.TrimRight(cleaned[:80], "-")
	}
	return cleaned
}
