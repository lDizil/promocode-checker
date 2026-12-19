package ingest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	minPromoCodeLen  = 3
	maxPromoCodeLen  = 32
	maxCategoryLen   = 64
	maxExcerptRunes  = 600
	currencyRUB      = "RUB"
	benefitPercent   = "percent"
	benefitFixed     = "fixed"
	benefitShipping  = "free_shipping"
	conditionUnknown = "unknown"
	platformBoth     = "both"
	platformApp      = "app"
	platformWeb      = "web"
	customerAll      = "all"
	customerNew      = "new"
	customerExisting = "existing"
)

var (
	moscowLocation = time.FixedZone("MSK", 3*60*60)

	personalMarkers = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])личн(?:ый|ого|ому|ом|ые|ая|ое)\s+(?:промо)?код`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])персональн(?:ый|ого|ому|ом|ые|ая|ое)\s+(?:промо)?код`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])индивидуальн(?:ый|ого|ому|ом|ые|ая|ое)\s+(?:промо)?код`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])одноразов(?:ый|ого|ому|ом|ые|ая|ое)(?:\s+(?:промо)?код)?`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])уникальн(?:ый|ого|ые)\s+(?:промо)?код`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])отдам\s+(?:свой\s+)?(?:промо)?код`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])подел(?:юсь|иться)\s+(?:своим\s+)?(?:промо)?кодом`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])мой\s+реферальн(?:ый|ая)`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])привязан(?:ы)?\s+к\s+(?:вашему\s+|конкретному\s+)?аккаунту`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])только\s+(?:для|в)\s+ваше(?:го|м)\s+аккаунт`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:на|только)\s+(?:1|одн(?:а|у))\s+активаци`),
		regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:на|для)\s+(?:1|одн(?:ого|о))\s+использовани`),
		regexp.MustCompile(`(?i)\bpersonal\s+code\b`),
		regexp.MustCompile(`(?i)\bone[- ]time\s+(?:promo\s*)?code\b`),
	}

	codeTokenPattern   = regexp.MustCompile(`^[A-Za-zА-Яа-яЁё0-9][A-Za-zА-Яа-яЁё0-9_-]{2,31}$`)
	codeTriggerPattern = regexp.MustCompile(`(?i)(?:(?:промокод(?:у|ом|а)?|промо-код(?:у|ом|а)?|промик(?:у|ом|а)?|по\s+коду|код\s+скидки|code)\s*(?:[:—–-]\s*|[«"'\x60])?|(?:промокоды|промо-коды|промики)\s*[:—–-]\s*[«"'\x60]?)([A-Za-zА-Яа-яЁё0-9][A-Za-zА-Яа-яЁё0-9_-]{2,31})[»"'\x60]?`)
	lineBulletCodePat  = regexp.MustCompile(`^(?:[^A-Za-zА-Яа-яЁё0-9\n]{0,8})([A-Z0-9][A-Z0-9_-]{3,31})\s+[—–-]\s+(?i:[сc]кидк|бесплатн|выгод|\d[\d \x{00a0}]{0,9}(?:[.,]\d{1,2})?\s*(?:%|₽|руб(?:\.|лей|ля)?|р(?:$|[^\p{L}\p{N}_])))`)
	promoContextCuePat = regexp.MustCompile(`(?i)(?:промокод|промо-код|промик|скидк|cкидк|купон|акци|доставк|заказ|выгод|promo|code)`)

	codeStopWords = map[string]struct{}{
		"тут": {}, "здесь": {}, "ниже": {}, "выше": {}, "ссылке": {}, "ссылка": {},
		"акции": {}, "акция": {}, "заказ": {}, "заказа": {}, "заказы": {}, "скидка": {},
		"скидку": {}, "скидки": {}, "промокод": {}, "промокода": {}, "промокоды": {},
		"рублей": {}, "рубля": {}, "приложении": {}, "приложение": {}, "сайте": {},
		"сайт": {}, "товары": {}, "доставка": {}, "доставку": {}, "купить": {},
		"подробнее": {}, "получить": {}, "правила": {}, "условия": {}, "яндекс": {},
		"яндекса": {}, "лавка": {}, "лавки": {}, "купер": {}, "купера": {},
		"вкусвилл": {}, "вкусвилла": {}, "самокат": {}, "самоката": {},
		"магнит": {}, "магнита": {}, "пятерочки": {}, "пятёрочки": {}, "вконтакте": {},
		"ozon": {}, "wildberries": {}, "http": {}, "https": {}, "promo": {}, "code": {},
		"для": {}, "при": {}, "без": {}, "или": {}, "все": {}, "это": {}, "что": {}, "как": {},
	}

	minOrderPattern   = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:(?:при\s+заказе|при\s+покупке|на\s+заказ(?:ы)?|заказ(?:а|е|ов)?|корзин[аеуы]|покупк[аеиу]|мин(?:имальн\p{L}*)?\s+сумм\p{L}*|чек\p{L}*)\s+)?от\s+(\d[\d \x{00a0}]{1,9}(?:[.,]\d{1,2})?)\s*(?:₽|руб(?:\.|лей|ля)?|р(?:$|[^\p{L}\p{N}_]))`)
	maxDiscountCapPat = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:макс(?:имальн\p{L}*)?\.?\s*(?:сумм\p{L}*\s*)?(?:[сc]кидк\p{L}*\s*)?(?:по\s+\p{L}+\s*)?(?:[:—–-]\s*)?|не\s+более\s+)\d[\d \x{00a0}]{0,9}(?:[.,]\d{1,2})?\s*(?:₽|руб(?:\.|лей|ля)?|р(?:$|[^\p{L}\p{N}_]))`)
	percentPattern    = regexp.MustCompile(`(?i)(?:[сc]кидк[аеиу]|выгод[аеиу]|кешб[эе]к|−|-)?\s*(\d{1,3}(?:[.,]\d{1,2})?)\s*%`)
	fixedMoneyCuePat  = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:[сc]кидк[аеиу]|выгод[аеиу]|минус|−|—|–|-|экономия|промокод[^.\n]{0,40}?\sна)\s*(\d[\d \x{00a0}]{1,9}(?:[.,]\d{1,2})?)\s*(?:₽|руб(?:\.|лей|ля)?|р(?:$|[^\p{L}\p{N}_]))`)
	freeShippingPat   = regexp.MustCompile(`(?i)бесплатн\p{L}+\s+доставк\p{L}*`)

	customerNewPat      = regexp.MustCompile(`(?i)(?:на\s+перв(?:ый|ые)\s+(?:\d+\s+)?заказ|перв(?:ый|ые)\s+(?:\d+\s+)?заказ|первого\s+заказа|новым\s+(?:клиентам|пользователям|покупателям)|новичкам|для\s+новых)`)
	customerExistingPat = regexp.MustCompile(`(?i)(?:на\s+повторный\s+заказ|повторн(?:ый|ые|ых)\s+заказ|действующим\s+(?:клиентам|пользователям)|существующим\s+(?:клиентам|пользователям)|для\s+всех\s+старых)`)
	customerAllPat      = regexp.MustCompile(`(?i)(?:на\s+(?:один\s+)?любой\s+заказ|для\s+всех\s+(?:клиентов|пользователей|покупателей)|первый\s+и\s+повторный)`)

	platformAppPat  = regexp.MustCompile(`(?i)(?:только\s+в\s+(?:мобильном\s+)?приложении|в\s+мобильном\s+приложении|в\s+приложении\s+(?:на|для)\s+(?:iphone|ios|android)|app[- ]only|в\s+app\s+store|в\s+google\s+play)`)
	platformWebPat  = regexp.MustCompile(`(?i)(?:только\s+на\s+сайте|на\s+веб[- ]сайте|в\s+веб[- ]версии|на\s+сайте)`)
	platformBothPat = regexp.MustCompile(`(?i)(?:на\s+сайте\s+(?:и|или)\s+в\s+приложении|в\s+приложении\s+(?:и|или)\s+на\s+сайте)`)

	numericDatePat = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:до|по|только)\s+(\d{1,2})\.(\d{1,2})(?:\.(\d{2,4}))?(?:\s+включительно)?`)
	russianDatePat = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:до|по|только)\s+(\d{1,2})\s+(января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря)(?:\s+(\d{4}))?(?:\s*г(?:\.|ода)?)?`)

	ruMonths = map[string]time.Month{
		"января":   time.January,
		"февраля":  time.February,
		"марта":    time.March,
		"апреля":   time.April,
		"мая":      time.May,
		"июня":     time.June,
		"июля":     time.July,
		"августа":  time.August,
		"сентября": time.September,
		"октября":  time.October,
		"ноября":   time.November,
		"декабря":  time.December,
	}
)

type ExtractResult struct {
	Offers            []NormalizedOffer
	FilteredPersonal  bool
	SkippedNoCode     bool
	SkippedNoMerchant int
	SkippedInvalid    int
}

type Extractor struct {
	merchants *MerchantResolver
}

func NewExtractor(merchants *MerchantResolver) *Extractor {
	if merchants == nil {
		merchants = NewMerchantResolver(nil)
	}
	return &Extractor{merchants: merchants}
}

func (e *Extractor) Extract(item RawItem) ExtractResult {
	fullText := strings.TrimSpace(item.Text)
	if fullText == "" {
		return ExtractResult{SkippedNoCode: true}
	}
	if IsPersonalOrOneTimeText(fullText) {
		return ExtractResult{FilteredPersonal: true}
	}

	codes := extractPromoCodes(fullText, item.CodeHints, item.SourceAdapter)
	if len(codes) == 0 {
		return ExtractResult{SkippedNoCode: true}
	}

	var res ExtractResult
	for _, code := range codes {
		ctxText := extractCodeContext(fullText, code)
		if IsPersonalOrOneTimeText(ctxText) {
			res.FilteredPersonal = true
			continue
		}

		merchant, ok := e.merchants.Resolve(ctxText, fullText, item.Links, item.Defaults)
		if !ok || strings.TrimSpace(merchant.Name) == "" {
			res.SkippedNoMerchant++
			continue
		}

		offer, buildErr := buildNormalizedOffer(item, code, ctxText, fullText, codes, merchant)
		if buildErr != nil {
			res.SkippedInvalid++
			continue
		}
		res.Offers = append(res.Offers, offer)
	}
	return res
}

func IsPersonalOrOneTimeText(text string) bool {
	for _, pat := range personalMarkers {
		if pat.MatchString(text) {
			return true
		}
	}
	return false
}

type scopedConditions struct {
	customerType string
	platform     string
	validUntil   *time.Time
}

func extractScopedConditions(ctxText, fullText, code string, allCodes []string, refTime time.Time) scopedConditions {
	multiCode := len(allCodes) > 1
	customerType := extractCustomerType(ctxText)
	if customerType == conditionUnknown {
		if multiCode {
			customerType = extractPrecedingSectionCustomerType(fullText, code, allCodes)
		} else {
			customerType = extractCustomerType(fullText)
		}
	}

	platform := extractPlatform(ctxText)
	if platform == conditionUnknown {
		if multiCode {
			platform = extractPrecedingSectionPlatform(fullText, code, allCodes)
		} else {
			platform = extractPlatform(fullText)
		}
	}

	validUntil := extractValidUntil(ctxText, refTime)
	if validUntil == nil {
		if multiCode {
			validUntil = extractPrecedingSectionValidUntil(fullText, code, allCodes, refTime)
		} else {
			validUntil = extractValidUntil(fullText, refTime)
		}
	}

	return scopedConditions{
		customerType: customerType,
		platform:     platform,
		validUntil:   validUntil,
	}
}

func buildNormalizedOffer(
	item RawItem,
	code, ctxText, fullText string,
	allCodes []string,
	merchant ResolvedMerchant,
) (NormalizedOffer, error) {
	multiCode := len(allCodes) > 1
	benefit := extractBenefit(ctxText)
	if benefit.Kind == nil && !multiCode {
		benefit = extractBenefit(fullText)
	}

	minOrderMinor, minOrderCurrency := extractMinOrder(ctxText)
	if minOrderMinor == nil && !multiCode {
		minOrderMinor, minOrderCurrency = extractMinOrder(fullText)
	}

	refTime := item.SeenAt
	if item.PublishedAt != nil && !item.PublishedAt.IsZero() {
		refTime = *item.PublishedAt
	}
	scoped := extractScopedConditions(ctxText, fullText, code, allCodes, refTime)
	customerType := scoped.customerType
	platform := scoped.platform
	validUntil := scoped.validUntil

	category := chooseCategory(merchant.Category, item.Defaults.DefaultCategory)
	sourceURL := sanitizeOptionalHTTPURL(item.URL)
	targetURL := pickTargetURL(item.TargetURL, item.Defaults.IsOfficial, item.Links, merchant)
	excerpt := truncateRunes(normalizeWhitespaceBlock(ctxText), maxExcerptRunes)
	if excerpt == "" {
		excerpt = truncateRunes(normalizeWhitespaceBlock(fullText), maxExcerptRunes)
	}

	title := buildOfferTitle(merchant.Name, code, benefit, minOrderMinor)
	descShort := buildFactualDescription(merchant.Name, benefit, minOrderMinor, customerType, platform, validUntil)
	var submittedMerchant *string
	if merchant.MerchantID == nil {
		name := merchant.Name
		submittedMerchant = &name
	}

	status := item.Defaults.QuarantineStatus
	if status == "" {
		status = QuarantinePending
	}

	extID := strings.TrimSpace(item.ExternalID)
	if extID == "" {
		extID = strings.ToUpper(code)
	} else {
		extID = extID + ":" + strings.ToUpper(code)
	}

	return NormalizeAndValidate(NormalizedOffer{
		SourceAdapter:         item.SourceAdapter,
		SourceKind:            item.SourceKind,
		SourceKey:             strings.TrimSpace(item.SourceKey),
		SourceName:            strings.TrimSpace(item.SourceName),
		ExternalID:            extID,
		SourceURL:             sourceURL,
		SourceSeenAt:          item.SeenAt.UTC(),
		RawExcerpt:            optionalStringPtr(excerpt),
		MerchantID:            merchant.MerchantID,
		SubmittedMerchantName: submittedMerchant,
		OfferType:             "promo_code",
		Title:                 optionalStringPtr(title),
		DescriptionShort:      optionalStringPtr(descShort),
		Code:                  code,
		Category:              category,
		Benefit:               benefit,
		ValidUntil:            validUntil,
		CustomerType:          customerType,
		Platform:              platform,
		MinOrderMinor:         minOrderMinor,
		MinOrderCurrency:      minOrderCurrency,
		TargetURL:             targetURL,
		IsPersonal:            false,
		IsOneTime:             false,
		PublicationStatus:     status,
	})
}

func extractPromoCodes(text string, hints []string, adapter AdapterKind) []string {
	seen := make(map[string]struct{})
	var codes []string
	addCode := func(candidate string) {
		trimmed := strings.TrimSpace(candidate)
		if !isValidPromoCode(trimmed) {
			return
		}
		key := strings.ToUpper(trimmed)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		codes = append(codes, trimmed)
	}

	for _, hint := range hints {
		trimmed := strings.TrimSpace(hint)
		if !isValidPromoCode(trimmed) {
			continue
		}
		if adapter == AdapterOfficialPage {
			ctx := extractCodeContext(text, trimmed)
			if !promoContextCuePat.MatchString(ctx) {
				continue
			}
		}
		addCode(trimmed)
	}

	matches := codeTriggerPattern.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		if len(m) > 1 {
			addCode(m[1])
		}
	}

	if promoContextCuePat.MatchString(text) {
		for line := range strings.SplitSeq(text, "\n") {
			trimmedLine := strings.TrimSpace(line)
			if m := lineBulletCodePat.FindStringSubmatch(trimmedLine); len(m) > 1 && isLikelyStructuredLineCode(m[1]) {
				addCode(m[1])
			}
		}
	}
	return codes
}

func isLikelyStructuredLineCode(candidate string) bool {
	if len(candidate) >= 6 {
		return true
	}
	for i := range len(candidate) {
		if candidate[i] >= '0' && candidate[i] <= '9' {
			return true
		}
	}
	return false
}

func isValidPromoCode(candidate string) bool {
	if candidate == "" {
		return false
	}
	runeCount := utf8.RuneCountInString(candidate)
	if runeCount < minPromoCodeLen || runeCount > maxPromoCodeLen {
		return false
	}
	if !codeTokenPattern.MatchString(candidate) {
		return false
	}
	if _, stop := codeStopWords[strings.ToLower(candidate)]; stop {
		return false
	}

	stats := classifyCodeRunes(candidate)
	if !stats.hasLetter || (stats.upperCount == 0 && !stats.hasDigit) {
		return false
	}
	// Reject ordinary Title-Case prose words (e.g. "Сервиса", "Подарки") without digits.
	if !stats.hasDigit && stats.upperCount == 1 && stats.lowerCount > 0 {
		first, _ := utf8.DecodeRuneInString(candidate)
		return !unicode.IsUpper(first)
	}
	return true
}

type codeRuneStats struct {
	hasLetter  bool
	hasDigit   bool
	upperCount int
	lowerCount int
}

func classifyCodeRunes(candidate string) codeRuneStats {
	var stats codeRuneStats
	for _, r := range candidate {
		switch {
		case unicode.IsUpper(r):
			stats.hasLetter = true
			stats.upperCount++
		case unicode.IsLower(r):
			stats.hasLetter = true
			stats.lowerCount++
		case unicode.IsLetter(r):
			stats.hasLetter = true
		case unicode.IsDigit(r):
			stats.hasDigit = true
		}
	}
	return stats
}

func extractCodeContext(fullText, code string) string {
	lines := strings.Split(fullText, "\n")
	for i, line := range lines {
		if !strings.Contains(line, code) {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if utf8.RuneCountInString(trimmed) >= 24 {
			return trimmed
		}
		var parts []string
		if i > 0 && strings.TrimSpace(lines[i-1]) != "" {
			parts = append(parts, strings.TrimSpace(lines[i-1]))
		}
		parts = append(parts, trimmed)
		if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			parts = append(parts, strings.TrimSpace(lines[i+1]))
		}
		return strings.Join(parts, " ")
	}
	return fullText
}

func extractMinOrder(text string) (minOrderMinor *int64, minOrderCurrency *string) {
	m := minOrderPattern.FindStringSubmatch(text)
	if len(m) < 2 {
		return nil, nil
	}
	minor, ok := parseMoneyToMinor(m[1])
	if !ok || minor <= 0 {
		return nil, nil
	}
	cur := currencyRUB
	return &minor, &cur
}

func extractBenefit(text string) ExtractedBenefit {
	if freeShippingPat.MatchString(text) && !percentPattern.MatchString(text) && !fixedMoneyCuePat.MatchString(text) {
		k := benefitShipping
		return ExtractedBenefit{Kind: &k}
	}

	cleaned := maxDiscountCapPat.ReplaceAllString(minOrderPattern.ReplaceAllString(text, " "), " ")

	if m := percentPattern.FindStringSubmatch(cleaned); len(m) > 1 {
		if numStr, ok := parsePositiveDecimal(m[1]); ok {
			if val, err := strconv.ParseFloat(numStr, 64); err == nil && val > 0 && val <= 100 {
				k := benefitPercent
				return ExtractedBenefit{Kind: &k, Value: &numStr}
			}
		}
	}

	if m := fixedMoneyCuePat.FindStringSubmatch(cleaned); len(m) > 1 {
		if numStr, ok := parsePositiveDecimal(m[1]); ok {
			k := benefitFixed
			c := currencyRUB
			return ExtractedBenefit{Kind: &k, Value: &numStr, Currency: &c}
		}
	}

	if freeShippingPat.MatchString(text) {
		k := benefitShipping
		return ExtractedBenefit{Kind: &k}
	}
	return ExtractedBenefit{}
}

func extractPrecedingSectionCustomerType(fullText, code string, allCodes []string) string {
	for _, line := range precedingSectionLines(fullText, code, allCodes) {
		if ct := extractCustomerType(line); ct != conditionUnknown {
			return ct
		}
	}
	return conditionUnknown
}

func extractPrecedingSectionPlatform(fullText, code string, allCodes []string) string {
	for _, line := range precedingSectionLines(fullText, code, allCodes) {
		if p := extractPlatform(line); p != conditionUnknown {
			return p
		}
	}
	return conditionUnknown
}

func extractPrecedingSectionValidUntil(fullText, code string, allCodes []string, refTime time.Time) *time.Time {
	for _, line := range precedingSectionLines(fullText, code, allCodes) {
		if dt := extractValidUntil(line, refTime); dt != nil {
			return dt
		}
	}
	return nil
}

// precedingSectionLines returns non-code lines before the code's line (closest first)
// so multi-code posts inherit section headers without leaking conditions from sibling codes.
func precedingSectionLines(fullText, code string, allCodes []string) []string {
	lines := strings.Split(fullText, "\n")
	codeLineIdx := -1
	for i, line := range lines {
		if strings.Contains(line, code) {
			codeLineIdx = i
			break
		}
	}
	if codeLineIdx <= 0 {
		return nil
	}
	out := make([]string, 0, codeLineIdx)
	for i := codeLineIdx - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || lineContainsAnyCode(trimmed, allCodes) {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func lineContainsAnyCode(line string, codes []string) bool {
	for _, code := range codes {
		if code != "" && strings.Contains(line, code) {
			return true
		}
	}
	return false
}

func extractCustomerType(text string) string {
	switch {
	case customerNewPat.MatchString(text) && !customerAllPat.MatchString(text):
		return customerNew
	case customerExistingPat.MatchString(text):
		return customerExisting
	case customerAllPat.MatchString(text):
		return customerAll
	default:
		return conditionUnknown
	}
}

func extractPlatform(text string) string {
	switch {
	case platformBothPat.MatchString(text):
		return platformBoth
	case platformAppPat.MatchString(text) && platformWebPat.MatchString(text):
		return platformBoth
	case platformAppPat.MatchString(text):
		return platformApp
	case platformWebPat.MatchString(text):
		return platformWeb
	default:
		return conditionUnknown
	}
}

func extractValidUntil(text string, reference time.Time) *time.Time {
	if reference.IsZero() {
		reference = time.Now().UTC()
	}
	refMSK := reference.In(moscowLocation)
	if dt := parseNumericDate(text, refMSK); dt != nil {
		return dt
	}
	return parseRussianDate(text, refMSK)
}

func parseNumericDate(text string, refMSK time.Time) *time.Time {
	return parseDateMatch(numericDatePat.FindStringSubmatch(text), refMSK, func(raw string) (time.Month, bool) {
		mon, err := strconv.Atoi(raw)
		if err != nil {
			return 0, false
		}
		return time.Month(mon), true
	})
}

func parseRussianDate(text string, refMSK time.Time) *time.Time {
	return parseDateMatch(russianDatePat.FindStringSubmatch(text), refMSK, func(raw string) (time.Month, bool) {
		mon, ok := ruMonths[strings.ToLower(raw)]
		return mon, ok
	})
}

func parseDateMatch(groups []string, refMSK time.Time, parseMonth func(string) (time.Month, bool)) *time.Time {
	if len(groups) < 3 {
		return nil
	}
	day, errD := strconv.Atoi(groups[1])
	mon, okMon := parseMonth(groups[2])
	if errD != nil || !okMon {
		return nil
	}
	year := inferYear(groups, 3, mon, refMSK)
	dt, ok := endOfDayMSK(year, mon, day)
	if !ok {
		return nil
	}
	return &dt
}

func inferYear(groups []string, idx int, month time.Month, refMSK time.Time) int {
	if len(groups) > idx && groups[idx] != "" {
		if parsedY, err := strconv.Atoi(groups[idx]); err == nil {
			if parsedY < 100 {
				parsedY += 2000
			}
			return parsedY
		}
	}
	year := refMSK.Year()
	if month < refMSK.Month()-6 {
		year++
	}
	return year
}

func endOfDayMSK(year int, month time.Month, day int) (time.Time, bool) {
	if year < 1 || year > 9999 || month < time.January || month > time.December || day < 1 || day > 31 {
		return time.Time{}, false
	}
	t := time.Date(year, month, day, 23, 59, 59, 0, moscowLocation)
	if t.Month() != month || t.Day() != day {
		return time.Time{}, false
	}
	utc := t.UTC()
	return utc, true
}

func parsePositiveDecimal(raw string) (string, bool) {
	clean := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(raw), "\u00a0", ""), " ", "")
	clean = strings.ReplaceAll(clean, ",", ".")
	val, err := strconv.ParseFloat(clean, 64)
	if err != nil || val <= 0 {
		return "", false
	}
	if strings.Contains(clean, ".") {
		trimmed := strings.TrimRight(strings.TrimRight(clean, "0"), ".")
		if trimmed == "" {
			return "", false
		}
		return trimmed, true
	}
	return clean, true
}

func parseMoneyToMinor(raw string) (int64, bool) {
	clean, ok := parsePositiveDecimal(raw)
	if !ok {
		return 0, false
	}
	parts := strings.SplitN(clean, ".", 2)
	rub, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || rub < 0 {
		return 0, false
	}
	var kop int64
	if len(parts) == 2 {
		frac := parts[1]
		switch len(frac) {
		case 1:
			frac += "0"
		case 2:
		default:
			frac = frac[:2]
		}
		kop, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, false
		}
	}
	return rub*100 + kop, true
}

func chooseCategory(merchantCat *string, defaultCat string) *string {
	if merchantCat != nil && strings.TrimSpace(*merchantCat) != "" {
		c := truncateRunes(strings.TrimSpace(*merchantCat), maxCategoryLen)
		return &c
	}
	trimmed := truncateRunes(strings.TrimSpace(defaultCat), maxCategoryLen)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// pickTargetURL only accepts links belonging to the resolved official merchant domain (never trackers or third-party links).
func pickTargetURL(explicit string, isOfficial bool, links []string, merchant ResolvedMerchant) *string {
	if isOfficial && explicit != "" && (MatchesMerchantHost(explicit, merchant) || merchant.SiteURL == "") {
		if cleaned := cleanOfficialTargetURL(explicit); cleaned != nil {
			return cleaned
		}
	}
	for _, link := range links {
		if MatchesMerchantHost(link, merchant) {
			if cleaned := cleanOfficialTargetURL(link); cleaned != nil {
				return cleaned
			}
		}
	}
	return sanitizeOptionalHTTPURL(merchant.SiteURL)
}

func describeBenefit(benefit ExtractedBenefit) string {
	if benefit.Kind == nil {
		return ""
	}
	switch *benefit.Kind {
	case benefitPercent:
		if benefit.Value == nil {
			return ""
		}
		return fmt.Sprintf("скидка %s%%", *benefit.Value)
	case benefitFixed:
		if benefit.Value == nil {
			return ""
		}
		cur := "₽"
		if benefit.Currency != nil && *benefit.Currency != currencyRUB {
			cur = *benefit.Currency
		}
		return fmt.Sprintf("скидка %s %s", *benefit.Value, cur)
	case benefitShipping:
		return "бесплатная доставка"
	default:
		return ""
	}
}

func capitalizeFirstRune(s string) string {
	if s == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

func buildOfferTitle(merchantName, code string, benefit ExtractedBenefit, minOrderMinor *int64) string {
	var title string
	if clause := describeBenefit(benefit); clause != "" {
		title = capitalizeFirstRune(clause) + " в " + merchantName
	} else {
		title = fmt.Sprintf("Промокод %s для %s", code, merchantName)
	}
	if minOrderMinor != nil && *minOrderMinor > 0 && *minOrderMinor%100 == 0 {
		title += fmt.Sprintf(" от %d ₽", *minOrderMinor/100)
	}
	return truncateRunes(title, 160)
}

// buildFactualDescription composes a strictly factual summary per ARD L-04 instead of copying source post text.
func buildFactualDescription(
	merchantName string,
	benefit ExtractedBenefit,
	minOrderMinor *int64,
	customerType, platform string,
	validUntil *time.Time,
) string {
	var parts []string
	if clause := describeBenefit(benefit); clause != "" {
		parts = append(parts, clause)
	}
	if minOrderMinor != nil && *minOrderMinor > 0 && *minOrderMinor%100 == 0 {
		parts = append(parts, fmt.Sprintf("от %d ₽", *minOrderMinor/100))
	}
	if label := customerTypeLabel(customerType); label != "" {
		parts = append(parts, label)
	}
	if label := platformLabel(platform); label != "" {
		parts = append(parts, label)
	}
	if validUntil != nil {
		parts = append(parts, "до "+validUntil.In(moscowLocation).Format("02.01.2006"))
	}
	if len(parts) == 0 {
		return "Промокод для " + merchantName
	}
	return truncateRunes(fmt.Sprintf("%s: %s", merchantName, strings.Join(parts, ", ")), 240)
}

func customerTypeLabel(customerType string) string {
	switch customerType {
	case customerNew:
		return "на первый заказ"
	case customerExisting:
		return "на повторный заказ"
	case customerAll:
		return "для всех клиентов"
	default:
		return ""
	}
}

func platformLabel(platform string) string {
	switch platform {
	case platformApp:
		return "в приложении"
	case platformWeb:
		return "на сайте"
	case platformBoth:
		return "на сайте и в приложении"
	default:
		return ""
	}
}

func normalizeWhitespaceBlock(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func optionalStringPtr(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes]))
}
