package ingest

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestExtractorExtractsConditionsAndEnforcesADR02(t *testing.T) {
	lavkaID := uuid.New()
	kuperID := uuid.New()
	magnitID := uuid.New()
	lentaID := uuid.New()
	catFood := "food"

	resolver := NewMerchantResolver([]MerchantRef{
		{ID: lavkaID, Name: "Яндекс Лавка", SiteURL: "https://lavka.yandex.ru", Category: &catFood},
		{ID: kuperID, Name: "Купер", SiteURL: "https://kuper.ru", Category: &catFood},
		{ID: magnitID, Name: "Магнит", SiteURL: "https://magnit.ru", Category: &catFood},
		{ID: lentaID, Name: "Лента", SiteURL: "https://lenta.com", Category: &catFood},
	})
	extractor := NewExtractor(resolver)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	t.Run("percent + min order + new customer + app platform + date + target_url cleanup", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "yandex_lavka_tg",
			SourceName:    "@yandex_lavka_tg",
			ExternalID:    "msg_2320",
			URL:           "https://t.me/yandex_lavka_tg/2320",
			Text:          "Скидка 25% на первый заказ от 1 000 ₽ в Яндекс Лавке по промокоду LAVKA25. Только в мобильном приложении до 31.12.2026.",
			CodeHints:     []string{"LAVKA25"},
			Links:         []string{"https://lavka.yandex.ru/promo?utm_source=tg&erid=2Vtzq123&city=msk"},
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.False(t, res.FilteredPersonal)
		require.Len(t, res.Offers, 1)
		o := res.Offers[0]
		require.Equal(t, "msg_2320:LAVKA25", o.ExternalID)
		require.Equal(t, lavkaID, *o.MerchantID)
		require.Equal(t, "LAVKA25", o.Code)
		require.Equal(t, QuarantinePending, o.PublicationStatus)
		require.NotNil(t, o.Benefit.Kind)
		require.Equal(t, "percent", *o.Benefit.Kind)
		require.NotNil(t, o.Benefit.Value)
		require.Equal(t, "25", *o.Benefit.Value)
		require.Nil(t, o.Benefit.Currency)
		require.NotNil(t, o.MinOrderMinor)
		require.Equal(t, int64(100000), *o.MinOrderMinor)
		require.Equal(t, "RUB", *o.MinOrderCurrency)
		require.Equal(t, "new", o.CustomerType)
		require.Equal(t, "app", o.Platform)
		require.NotNil(t, o.ValidUntil)
		require.Equal(t, time.Date(2026, 12, 31, 20, 59, 59, 0, time.UTC), *o.ValidUntil)
		require.NotNil(t, o.TargetURL)
		require.Equal(t, "https://lavka.yandex.ru/promo?city=msk", *o.TargetURL)
		require.NotNil(t, o.DescriptionShort)
		require.NotContains(t, *o.DescriptionShort, "LAVKA25")
		require.Contains(t, *o.DescriptionShort, "Яндекс Лавка: скидка 25%")
		require.False(t, o.IsPersonal)
		require.False(t, o.IsOneTime)
	})

	t.Run("multi-code post isolates context per code", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "kuper_ru",
			SourceName:    "@kuper_ru",
			ExternalID:    "msg_5091",
			URL:           "https://t.me/kuper_ru/5091",
			Text:          "Подборка на выходные:\nМагнит — скидка 300 ₽ по промокоду MJUNES на заказ от 1 500 ₽.\nЛента — бесплатная доставка по промокоду LENTASHIP до 20 декабря.",
			CodeHints:     []string{"MJUNES", "LENTASHIP"},
			PublishedAt:   &now,
			SeenAt:        now,
			Defaults:      SourceDefaults{DefaultMerchantName: "Купер"},
		})
		require.Len(t, res.Offers, 2)

		first := res.Offers[0]
		require.Equal(t, "msg_5091:MJUNES", first.ExternalID)
		require.Equal(t, magnitID, *first.MerchantID)
		require.Equal(t, "fixed", *first.Benefit.Kind)
		require.Equal(t, "300", *first.Benefit.Value)
		require.Equal(t, "RUB", *first.Benefit.Currency)
		require.Equal(t, int64(150000), *first.MinOrderMinor)

		second := res.Offers[1]
		require.Equal(t, "msg_5091:LENTASHIP", second.ExternalID)
		require.Equal(t, lentaID, *second.MerchantID)
		require.Equal(t, "free_shipping", *second.Benefit.Kind)
		require.Nil(t, second.Benefit.Value)
		require.Nil(t, second.MinOrderMinor)
		require.NotNil(t, second.ValidUntil)
	})

	t.Run("cyrillic code without code tags via regex trigger", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "kuper_ru",
			SourceName:    "@kuper_ru",
			ExternalID:    "msg_5090",
			URL:           "https://t.me/kuper_ru/5090",
			Text:          "На первый заказ от 700 ₽ — скидка 40% по промокоду «40вау» в приложении на iPhone.",
			SeenAt:        now,
			Defaults:      SourceDefaults{DefaultMerchantName: "Купер"},
		})
		require.Len(t, res.Offers, 1)
		require.Equal(t, "40вау", res.Offers[0].Code)
		require.Equal(t, "percent", *res.Offers[0].Benefit.Kind)
		require.Equal(t, "40", *res.Offers[0].Benefit.Value)
		require.Equal(t, int64(70000), *res.Offers[0].MinOrderMinor)
		require.Equal(t, "app", res.Offers[0].Platform)
	})

	t.Run("ADR-02 blocks personal and one-time codes", func(t *testing.T) {
		for _, text := range []string{
			"Отдам свой промокод MYCODE123 в Яндекс Лавку",
			"Персональный промокод LAVKA1 только для вашего аккаунта",
			"Одноразовый код на 1 активацию: ONETIME99",
			"Личный код KUPER77, привязан к аккаунту",
		} {
			res := extractor.Extract(RawItem{
				SourceAdapter: AdapterTelegramChannel,
				SourceKind:    SourceKindPartnerChannel,
				SourceKey:     "deals",
				SourceName:    "@deals",
				ExternalID:    "msg_99",
				Text:          text,
				CodeHints:     []string{"MYCODE123", "LAVKA1", "ONETIME99", "KUPER77"},
				SeenAt:        now,
				Defaults:      SourceDefaults{DefaultMerchantName: "Купер"},
			})
			require.True(t, res.FilteredPersonal, "text should be filtered: %s", text)
			require.Empty(t, res.Offers)
		}
	})

	t.Run("unformalisable benefit stays pending with nil benefit_kind", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "kuper_ru",
			SourceName:    "@kuper_ru",
			ExternalID:    "msg_gift",
			Text:          "Подарок к заказу от 1 000 ₽ по промокоду GIFT26.",
			CodeHints:     []string{"GIFT26"},
			SeenAt:        now,
			Defaults:      SourceDefaults{DefaultMerchantName: "Купер"},
		})
		require.Len(t, res.Offers, 1)
		require.Nil(t, res.Offers[0].Benefit.Kind)
		require.Nil(t, res.Offers[0].Benefit.Value)
		require.Nil(t, res.Offers[0].Benefit.Currency)
		require.Equal(t, QuarantinePending, res.Offers[0].PublicationStatus)
	})

	t.Run("post without actual code word skips cleanly without false positives", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "yandex_lavka_tg",
			SourceName:    "@yandex_lavka_tg",
			ExternalID:    "msg_2321",
			Text:          "Дарим промокоды на заказы в Лавке и подарки для покупок на сайте!",
			SeenAt:        now,
			Defaults:      SourceDefaults{DefaultMerchantName: "Яндекс Лавка"},
		})
		require.True(t, res.SkippedNoCode)
		require.Empty(t, res.Offers)
	})

	t.Run("L-04 factual description never copies promo prose and rejects third-party shorteners", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "yandex_lavka_tg",
			SourceName:    "@yandex_lavka_tg",
			ExternalID:    "msg_l04",
			URL:           "https://t.me/yandex_lavka_tg/900",
			TargetURL:     "https://t.me/redirect_bot?start=spam",
			Links:         []string{"https://bit.ly/deal123", "https://t.me/some_channel"},
			Text:          "Успейте забрать супер-выгоду прямо сейчас!!! По промокоду L04TEST скидка 15% на заказ от 900 ₽ в Яндекс Лавке.",
			CodeHints:     []string{"L04TEST"},
			SeenAt:        now,
			Defaults:      SourceDefaults{IsOfficial: true, DefaultMerchantName: "Яндекс Лавка"},
		})
		require.Len(t, res.Offers, 1)
		o := res.Offers[0]
		require.NotNil(t, o.DescriptionShort)
		require.Equal(t, "Яндекс Лавка: скидка 15%, от 900 ₽", *o.DescriptionShort)
		require.NotContains(t, *o.DescriptionShort, "супер-выгоду")
		require.NotNil(t, o.TargetURL)
		require.Equal(t, "https://lavka.yandex.ru", *o.TargetURL)
	})

	t.Run("official page code hints require promo context", func(t *testing.T) {
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterOfficialPage,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "vkusvill.ru/legal",
			SourceName:    "ВкусВилл",
			ExternalID:    "page:HTTP404",
			URL:           "https://vkusvill.ru/legal",
			Text:          "Технический параметр: используйте идентификатор HTTP404 при обращении в поддержку.",
			CodeHints:     []string{"HTTP404"},
			SeenAt:        now,
			Defaults:      SourceDefaults{IsOfficial: true, DefaultMerchantName: "ВкусВилл"},
		})
		require.True(t, res.SkippedNoCode)
		require.Empty(t, res.Offers)
	})
}

func TestExtractorRealRussianTelegramPatterns(t *testing.T) {
	magnitID := uuid.New()
	ozonID := uuid.New()
	wbID := uuid.New()
	lentaID := uuid.New()
	catFood := "food"
	catMkt := "marketplaces"

	resolver := NewMerchantResolver([]MerchantRef{
		{ID: magnitID, Name: "Магнит", SiteURL: "https://magnit.ru", Category: &catFood},
		{ID: ozonID, Name: "Ozon", SiteURL: "https://ozon.ru", Category: &catMkt},
		{ID: wbID, Name: "Wildberries", SiteURL: "https://wildberries.ru", Category: &catMkt},
		{ID: lentaID, Name: "Лента", SiteURL: "https://lenta.com", Category: &catFood},
	})
	extractor := NewExtractor(resolver)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("multi-section post scopes customer_type per section and handles homoglyph cкидка", func(t *testing.T) {
		post := "МАГНИТ\nНа ПОВТОРНЫЕ заказы:\n" +
			"• 21GVPAWDQ0 — скидка 21% от 2800₽ в Гипер (макс. 2000₽).\n" +
			"На ПЕРВЫЕ заказы:\n" +
			"• 1AVL0R65 — cкидка 36% от 1200₽ в Экспресс (макс. 500₽)\n" +
			"• VM511M6HLP — cкидка 35% от 1500₽ в Мигом и Косметик (макс. 550₽)"
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promo_shopping",
			SourceName:    "@promo_shopping",
			ExternalID:    "msg_27605",
			URL:           "https://t.me/promo_shopping/27605",
			Text:          post,
			CodeHints:     []string{"21GVPAWDQ0", "1AVL0R65", "VM511M6HLP"},
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, res.Offers, 3)
		require.Equal(t, "existing", res.Offers[0].CustomerType)
		require.Equal(t, "new", res.Offers[1].CustomerType)
		require.Equal(t, "new", res.Offers[2].CustomerType)
		require.Equal(t, "36", *res.Offers[1].Benefit.Value)
		require.Equal(t, int64(120000), *res.Offers[1].MinOrderMinor)
	})

	t.Run("WB alias resolves to Wildberries without leaking sibling platform", func(t *testing.T) {
		post := "А для заказа применяйте промокоды:\n" +
			"• WOW-TXPF — скидка 20% на сайте магазина\n" +
			"• DECFE18C2B3D — скидка 10% на заказы продукции Geltek на WB\n" +
			"• OZON10CODE — скидка 10% на Ozon"
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promo_shopping",
			SourceName:    "@promo_shopping",
			ExternalID:    "msg_27607",
			URL:           "https://t.me/promo_shopping/27607",
			Text:          post,
			CodeHints:     []string{"WOW-TXPF", "DECFE18C2B3D", "OZON10CODE"},
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, res.Offers, 3)
		require.Equal(t, "DECFE18C2B3D", res.Offers[1].Code)
		require.NotNil(t, res.Offers[1].MerchantID)
		require.Equal(t, wbID, *res.Offers[1].MerchantID)
		require.Equal(t, "unknown", res.Offers[1].Platform)
		require.Equal(t, ozonID, *res.Offers[2].MerchantID)
	})

	t.Run("М.Косметик resolves to Магнит and inherits header date", func(t *testing.T) {
		post := "М.Косметик - СКИДКА 42% ДЛЯ ВСЕХ. Только 19 декабря.\n" +
			"➧ 19DGBOT44I - скидка 42% от 2500₽ (макс. 2000₽) на один любой заказ, только 19 декабря.\n" +
			"➧ GK4HP55G5 - скидка 51% от 1 500₽ (макс. 1500₽) на первый заказ в М.Косметик"
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promo_shopping",
			SourceName:    "@promo_shopping",
			ExternalID:    "msg_27603",
			URL:           "https://t.me/promo_shopping/27603",
			Text:          post,
			CodeHints:     []string{"19DGBOT44I", "GK4HP55G5"},
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, res.Offers, 2)
		for _, o := range res.Offers {
			require.NotNil(t, o.MerchantID)
			require.Equal(t, magnitID, *o.MerchantID)
			require.NotNil(t, o.ValidUntil)
			require.Equal(t, time.Date(2026, 12, 19, 20, 59, 59, 0, time.UTC), *o.ValidUntil)
		}
		require.Equal(t, "all", res.Offers[0].CustomerType)
		require.Equal(t, "new", res.Offers[1].CustomerType)
	})

	t.Run("untagged bulleted promo lines in Russian deal post", func(t *testing.T) {
		post := "Подарки в Ленте Онлайн!\n" +
			"При оформлении заказа вводите промокод на скидку:\n" +
			"VKUS1757 - 500р от 1800р на первые 3 заказа (общая экономия 1500р)\n" +
			"LENT1753 - 400р от 2000р на любой заказ\n" +
			"Не суммируется со скидками, макс.сумма скидки по промо - 1000р\n" +
			"WOW1794 - 25% от 1800р на первые 2 заказа"
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promocode_ru",
			SourceName:    "@promocode_ru",
			ExternalID:    "msg_913",
			URL:           "https://t.me/promocode_ru/913",
			Text:          post,
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, res.Offers, 3)

		require.Equal(t, "VKUS1757", res.Offers[0].Code)
		require.Equal(t, lentaID, *res.Offers[0].MerchantID)
		require.Equal(t, "fixed", *res.Offers[0].Benefit.Kind)
		require.Equal(t, "500", *res.Offers[0].Benefit.Value)
		require.Equal(t, int64(180000), *res.Offers[0].MinOrderMinor)
		require.Equal(t, "new", res.Offers[0].CustomerType)

		require.Equal(t, "LENT1753", res.Offers[1].Code)
		require.Equal(t, "fixed", *res.Offers[1].Benefit.Kind)
		require.Equal(t, "400", *res.Offers[1].Benefit.Value)
		require.Equal(t, "all", res.Offers[1].CustomerType)

		require.Equal(t, "WOW1794", res.Offers[2].Code)
		require.Equal(t, "percent", *res.Offers[2].Benefit.Kind)
		require.Equal(t, "25", *res.Offers[2].Benefit.Value)
		require.Equal(t, "new", res.Offers[2].CustomerType)
	})

	t.Run("known unresolved retail chains Дикси and Ашан plus colloquial промик", func(t *testing.T) {
		post := "Промокоды в Дикси на декабрь 2026\n" +
			"Для заказа на сайте или в приложении:\n" +
			"🔸WEBADV1145 — скидка 20% при покупке от 2000₽. До 23.12\n" +
			"🔸WEBADV1880 — скидка 20% на первый заказ от 1500₽. До 24.12"
		res := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promo_shopping",
			SourceName:    "@promo_shopping",
			ExternalID:    "msg_27602",
			URL:           "https://t.me/promo_shopping/27602",
			Text:          post,
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, res.Offers, 2)
		require.Nil(t, res.Offers[0].MerchantID)
		require.Equal(t, "Дикси", *res.Offers[0].SubmittedMerchantName)
		require.Equal(t, "both", res.Offers[0].Platform)
		require.Equal(t, "unknown", res.Offers[0].CustomerType)
		require.Equal(t, "new", res.Offers[1].CustomerType)

		promikRes := extractor.Extract(RawItem{
			SourceAdapter: AdapterTelegramChannel,
			SourceKind:    SourceKindPartnerChannel,
			SourceKey:     "promo_shopping",
			SourceName:    "@promo_shopping",
			ExternalID:    "msg_27606",
			Text:          "Также проверяйте промик ALL1000 в Яндекс Маркете!",
			PublishedAt:   &now,
			SeenAt:        now,
		})
		require.Len(t, promikRes.Offers, 1)
		require.Equal(t, "ALL1000", promikRes.Offers[0].Code)
		require.Equal(t, "Яндекс Маркет", *promikRes.Offers[0].SubmittedMerchantName)

		titleCaseRes := extractor.Extract(RawItem{
			SourceAdapter: AdapterOfficialPage,
			SourceKind:    SourceKindOfficialPage,
			SourceKey:     "yandex.ru/legal/promocode_eda",
			ExternalID:    "page",
			Text:          "Правила использования Промокодов Сервиса. Примените промокод Магазина при покупке.",
			SeenAt:        now,
			Defaults:      SourceDefaults{IsOfficial: true, DefaultMerchantName: "Яндекс Лавка"},
		})
		require.True(t, titleCaseRes.SkippedNoCode)
		require.Empty(t, titleCaseRes.Offers)
	})
}

func TestNormalizeAndValidateEnforcesConstraints(t *testing.T) {
	now := time.Now().UTC()
	mID := uuid.New()

	// Never allows published status even if caller attempts to pass it.
	valid, err := NormalizeAndValidate(NormalizedOffer{
		SourceAdapter:     AdapterTelegramChannel,
		SourceKind:        SourceKindOfficialPage,
		SourceKey:         "yandex_lavka_tg",
		ExternalID:        "msg_1:TEST",
		SourceSeenAt:      now,
		MerchantID:        &mID,
		Code:              "TEST",
		PublicationStatus: QuarantineStatus("published"),
	})
	require.NoError(t, err)
	require.Equal(t, QuarantinePending, valid.PublicationStatus)
	require.NotEmpty(t, valid.ChangeHash)

	// Rejects personal / one_time flags.
	_, err = NormalizeAndValidate(NormalizedOffer{
		SourceAdapter: AdapterTelegramChannel,
		SourceKey:     "ch",
		ExternalID:    "1:CODE",
		MerchantID:    &mID,
		Code:          "CODE",
		IsPersonal:    true,
	})
	require.ErrorIs(t, err, ErrInvalidOffer)

	// Clears invalid benefit (> 100%) and invalid URL with userinfo instead of breaking CHECK constraints.
	badPercentKind := "percent"
	badPercentVal := "150"
	badURL := "https://demo@lavka.yandex.ru/promo"
	sanitized, err := NormalizeAndValidate(NormalizedOffer{
		SourceAdapter:     AdapterOfficialPage,
		SourceKey:         "lavka",
		ExternalID:        "1:CODE",
		MerchantID:        &mID,
		Code:              "CODE",
		Benefit:           ExtractedBenefit{Kind: &badPercentKind, Value: &badPercentVal},
		TargetURL:         &badURL,
		PublicationStatus: QuarantineCheckOnly,
	})
	require.NoError(t, err)
	require.Nil(t, sanitized.Benefit.Kind)
	require.Nil(t, sanitized.Benefit.Value)
	require.Nil(t, sanitized.TargetURL)
	require.Equal(t, QuarantineCheckOnly, sanitized.PublicationStatus)

	// Rejects Inf/NaN benefit values and clears whitespace-only strings cleanly.
	fixedKind := "fixed"
	infVal := "+Inf"
	cur := "RUB"
	blankTitle := "   \t\n  "
	infSanitized, err := NormalizeAndValidate(NormalizedOffer{
		SourceAdapter:     AdapterOfficialPage,
		SourceKey:         "lavka",
		ExternalID:        "2:CODE",
		MerchantID:        &mID,
		Code:              "CODE",
		Title:             &blankTitle,
		Benefit:           ExtractedBenefit{Kind: &fixedKind, Value: &infVal, Currency: &cur},
		PublicationStatus: QuarantinePending,
	})
	require.NoError(t, err)
	require.Nil(t, infSanitized.Title)
	require.Nil(t, infSanitized.Benefit.Kind)
	require.Nil(t, infSanitized.Benefit.Value)
}
