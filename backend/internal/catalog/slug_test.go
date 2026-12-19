package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeriveMerchantSlug(t *testing.T) {
	cases := []struct {
		name    string
		siteURL string
		want    string
	}{
		{name: "Яндекс Лавка", siteURL: "https://lavka.yandex.ru", want: "yandex-lavka"},
		{name: "Купер", siteURL: "https://kuper.ru", want: "kuper"},
		{name: "ВкусВилл", siteURL: "https://vkusvill.ru", want: "vkusvill"},
		{name: "Самокат", siteURL: "https://samokat.ru", want: "samokat"},
		{name: "Магнит", siteURL: "https://magnit.ru", want: "magnit"},
		{name: "Пятёрочка", siteURL: "https://5ka.ru", want: "pyaterochka"},
		{name: "Пятерочка", siteURL: "https://custom.example", want: "pyaterochka"},
		{name: "Ozon", siteURL: "https://ozon.ru", want: "ozon"},
		{name: "Wildberries", siteURL: "https://wildberries.ru", want: "wildberries"},
		{name: "Любой Магазин", siteURL: "https://www.lavka.yandex.ru/promo", want: "yandex-lavka"},
		{name: "Дикси", siteURL: "https://dixy.ru", want: "dixi"},
		{name: "Яндекс Маркет", siteURL: "https://market.yandex.ru", want: "yandex-market"},
		{name: "Ozon Fresh!", siteURL: "https://fresh.ozon.ru", want: "ozon-fresh"},
		{name: "!!!", siteURL: "https://www.shop-example.ru/path", want: "shop-example-ru"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, DeriveMerchantSlug(tc.name, tc.siteURL), "name=%q url=%q", tc.name, tc.siteURL)
	}
}

func TestNormalizeMerchantSlug(t *testing.T) {
	t.Run("valid slug normalized to lowercase", func(t *testing.T) {
		raw := new("  Yandex-Lavka-2  ")
		require.NoError(t, NormalizeMerchantSlug(&raw))
		require.NotNil(t, raw)
		assert.Equal(t, "yandex-lavka-2", *raw)
	})

	t.Run("blank slug resets to nil", func(t *testing.T) {
		raw := new("   ")
		require.NoError(t, NormalizeMerchantSlug(&raw))
		assert.Nil(t, raw)
	})

	for _, bad := range []string{"-lead", "trail-", "double--dash", "has space", "кириллица", "bad_underscore"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			raw := new(bad)
			err := NormalizeMerchantSlug(&raw)
			require.ErrorIs(t, err, ErrInvalidInput)
		})
	}
}
