package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

const (
	seedCategoryFood         = "food"
	seedCategoryMarketplaces = "marketplaces"
)

// BaseMerchantSeed describes one priority real Russian merchant from BR-811.
type BaseMerchantSeed struct {
	ID          uuid.UUID
	Slug        string
	Name        string
	SiteURL     string
	Description string
	Category    string
	Featured    bool
	HowToApply  []string
}

type SeedBaseMerchantsResult struct {
	Total    int
	Inserted int
	Existing int
}

// BaseMerchants returns the 8 priority Russian merchants (BR-811) with deterministic UUIDs
// that do not collide with backend/testdata/demo_catalog.sql.
func BaseMerchants() []BaseMerchantSeed {
	out := make([]BaseMerchantSeed, len(baseMerchantSeeds))
	for i := range baseMerchantSeeds {
		m := baseMerchantSeeds[i]
		m.HowToApply = append([]string(nil), m.HowToApply...)
		out[i] = m
	}
	return out
}

var baseMerchantSeeds = []BaseMerchantSeed{
	{
		ID:          uuid.MustParse("7b6f2b10-0001-4000-8000-000000000001"),
		Slug:        "yandex-lavka",
		Name:        "Яндекс Лавка",
		SiteURL:     "https://lavka.yandex.ru",
		Description: "Быстрая доставка продуктов и готовой еды от Яндекса",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Соберите корзину на сайте или в приложении Яндекс Лавки",
			"Перейдите к оформлению заказа и введите промокод в поле «Промокод» до оплаты",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0002-4000-8000-000000000002"),
		Slug:        "kuper",
		Name:        "Купер",
		SiteURL:     "https://kuper.ru",
		Description: "Доставка продуктов и товаров из супермаркетов и ресторанов",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Выберите магазин и соберите корзину на сайте или в приложении Купера",
			"Войдите в аккаунт и введите промокод на шаге оформления заказа до оплаты",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0003-4000-8000-000000000003"),
		Slug:        "vkusvill",
		Name:        "ВкусВилл",
		SiteURL:     "https://vkusvill.ru",
		Description: "Магазины и доставка продуктов для здорового питания",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Добавьте товары в корзину на сайте или в приложении ВкусВилл",
			"Введите промокод в корзине перед подтверждением заказа",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0004-4000-8000-000000000004"),
		Slug:        "samokat",
		Name:        "Самокат",
		SiteURL:     "https://samokat.ru",
		Description: "Экспресс-доставка продуктов и товаров для дома",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Соберите заказ в приложении Самоката",
			"Нажмите «Промокод» на экране корзины и примените код перед оплатой",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0005-4000-8000-000000000005"),
		Slug:        "magnit",
		Name:        "Магнит",
		SiteURL:     "https://magnit.ru",
		Description: "Доставка из Магнит Экспресс, Гипер и Магнит Косметик",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Выберите формат доставки (Экспресс, Гипер или Косметик) в приложении «Магнит»",
			"Введите промокод в корзине до оформления заказа",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0006-4000-8000-000000000006"),
		Slug:        "pyaterochka",
		Name:        "Пятёрочка",
		SiteURL:     "https://5ka.ru",
		Description: "Доставка продуктов и товаров повседневного спроса из Пятёрочки",
		Category:    seedCategoryFood,
		Featured:    true,
		HowToApply: []string{
			"Соберите корзину в мобильном приложении «Пятёрочка»",
			"Введите промокод в поле скидки на этапе оформления заказа",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0007-4000-8000-000000000007"),
		Slug:        "ozon",
		Name:        "Ozon",
		SiteURL:     "https://ozon.ru",
		Description: "Маркетплейс с доставкой товаров, электроники и продуктов",
		Category:    seedCategoryMarketplaces,
		Featured:    true,
		HowToApply: []string{
			"Откройте корзину или раздел «Кодовые слова и сертификаты» в Ozon",
			"Активируйте промокод и проверьте применение скидки перед оплатой",
		},
	},
	{
		ID:          uuid.MustParse("7b6f2b10-0008-4000-8000-000000000008"),
		Slug:        "wildberries",
		Name:        "Wildberries",
		SiteURL:     "https://wildberries.ru",
		Description: "Крупный маркетплейс одежды, товаров для дома и электроники",
		Category:    seedCategoryMarketplaces,
		Featured:    true,
		HowToApply: []string{
			"Добавьте подходящие товары в корзину на сайте или в приложении Wildberries",
			"Введите промокод в специальное поле при оформлении заказа, если акция поддерживает ввод кода",
		},
	},
}

// SeedBaseMerchants idempotently inserts any missing priority Russian merchants without
// modifying existing merchant fields, visibility, verification flags, or archive state.
func (s *CatalogStore) SeedBaseMerchants(ctx context.Context) (SeedBaseMerchantsResult, error) {
	merchants := BaseMerchants()
	result := SeedBaseMerchantsResult{Total: len(merchants)}

	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if lockErr := q.AcquireBaseMerchantsSeedLock(ctx); lockErr != nil {
			return fmt.Errorf("acquire base merchants seed lock: %w", lockErr)
		}
		for i := range merchants {
			m := &merchants[i]
			desc := m.Description
			cat := m.Category
			rows, insErr := q.SeedBaseMerchantIfMissing(ctx, catalogsql.SeedBaseMerchantIfMissingParams{
				ID:          m.ID,
				Slug:        m.Slug,
				Name:        m.Name,
				SiteURL:     m.SiteURL,
				Description: &desc,
				Category:    &cat,
				Featured:    m.Featured,
				HowToApply:  m.HowToApply,
			})
			if insErr != nil {
				return fmt.Errorf("seed base merchant %q: %w", m.Name, insErr)
			}
			if rows > 0 {
				result.Inserted++
			} else {
				result.Existing++
				if _, bfErr := q.BackfillBaseMerchantSlugIfMissing(ctx, catalogsql.BackfillBaseMerchantSlugIfMissingParams{
					ID:      m.ID,
					Slug:    m.Slug,
					Name:    m.Name,
					SiteURL: m.SiteURL,
				}); bfErr != nil {
					return fmt.Errorf("backfill base merchant slug %q: %w", m.Name, bfErr)
				}
			}
		}
		return nil
	})
	if err != nil {
		return SeedBaseMerchantsResult{}, err
	}
	return result, nil
}
