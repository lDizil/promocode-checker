import { describe, expect, it } from 'vitest'

import type { V1PromoCode } from '@/common/catalog-v1.ts'

import {
  buildPromoCodePatch,
  hasPromoCodeEditErrors,
  majorToMinor,
  promoCodeToDraft,
  validatePromoCodeDraft,
} from './promocode-patch.ts'

const INITIAL_PROMO: V1PromoCode = {
  id: '22222222-2222-4222-8222-222222222201',
  merchant_id: '11111111-1111-4111-8111-111111111101',
  code: 'SAMOKAT300',
  category: 'food',
  benefit: { kind: 'fixed', value: '300', currency: 'RUB' },
  conditions: {
    customer_type: 'new',
    platform: 'app',
    min_order_minor: 150000,
    min_order_currency: 'RUB',
    exclude_products: ['Алкоголь'],
  },
  valid_from: '2026-11-01T00:00:00Z',
  valid_until: '2026-12-31T20:59:00Z',
  apply_url: 'https://samokat.ru/promo/samokat300',
  verification_enabled: true,
}

describe('promocode-patch validation & diff builder', () => {
  it('converts major amounts to minor integer units without floating point drift', () => {
    expect(majorToMinor('19.99', 'USD')).toBe(1999)
    expect(majorToMinor('1500', 'RUB')).toBe(150000)
    expect(majorToMinor('150.5', 'RUB')).toBe(15050)
    expect(majorToMinor('0', 'RUB')).toBe(0)
    expect(majorToMinor('500', 'JPY')).toBe(500)
    expect(majorToMinor('500.5', 'JPY')).toBeNull()
    expect(majorToMinor('1.255', 'KWD')).toBe(1255)
    expect(majorToMinor('1.2555', 'KWD')).toBeNull()
    expect(majorToMinor('-10', 'RUB')).toBeNull()
  })

  it('returns null patch when draft is untouched and skips target_url unless touched', () => {
    const draft = promoCodeToDraft(INITIAL_PROMO)
    expect(hasPromoCodeEditErrors(validatePromoCodeDraft(draft))).toBe(false)
    expect(buildPromoCodePatch(INITIAL_PROMO, draft)).toBeNull()

    const benefitChanged = buildPromoCodePatch(INITIAL_PROMO, {
      ...draft,
      benefitKind: 'percent',
      benefitValue: '15.5',
    })
    expect(benefitChanged).toEqual({
      benefit: { kind: 'percent', value: '15.5' },
    })
  })

  it('enforces backend editor.go validation rules for percent, fixed, min_order, dates, and product lists', () => {
    const base = promoCodeToDraft(INITIAL_PROMO)

    expect(
      validatePromoCodeDraft({
        ...base,
        benefitKind: 'percent',
        benefitValue: '100.1',
      }).benefitValue,
    ).toBeDefined()

    expect(
      validatePromoCodeDraft({
        ...base,
        benefitKind: 'fixed',
        benefitValue: '0',
        benefitCurrency: 'ru',
      }),
    ).toMatchObject({
      benefitValue: expect.any(String),
      benefitCurrency: expect.any(String),
    })

    expect(
      validatePromoCodeDraft({
        ...base,
        minOrderMajor: '1000',
        minOrderCurrency: '',
      }).minOrderCurrency,
    ).toBeDefined()

    expect(
      validatePromoCodeDraft({
        ...base,
        validFrom: '2026-12-31T10:00',
        validUntil: '2026-12-01T10:00',
      }).validUntil,
    ).toBeDefined()

    expect(
      validatePromoCodeDraft({
        ...base,
        includeProductsText: Array.from({ length: 101 }, (_, i) => `Товар ${i}`).join('\n'),
      }).includeProductsText,
    ).toBeDefined()

    expect(
      validatePromoCodeDraft({
        ...base,
        targetUrl: 'ftp://bad.example',
        targetUrlTouched: true,
      }).targetUrl,
    ).toBeDefined()
  })

  it('supports free_shipping, clearing min_order/dates/target_url, and updating product lists', () => {
    const draft = promoCodeToDraft(INITIAL_PROMO)
    const patch = buildPromoCodePatch(INITIAL_PROMO, {
      ...draft,
      benefitKind: 'free_shipping',
      minOrderMajor: '',
      minOrderCurrency: '',
      includeProductsText: 'Кофе\nЧай',
      excludeProductsText: '',
      validFrom: '',
      validUntil: '',
      targetUrl: '',
      targetUrlTouched: true,
    })

    expect(patch).toEqual({
      benefit: { kind: 'free_shipping' },
      conditions: {
        customer_type: 'new',
        platform: 'app',
        include_products: ['Кофе', 'Чай'],
      },
      valid_from: null,
      valid_until: null,
      target_url: null,
    })
  })
})
