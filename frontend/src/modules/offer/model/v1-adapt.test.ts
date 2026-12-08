import { describe, expect, it } from 'vitest'

import { buildConditions } from './conditions.ts'
import { summarizeOffers, viewOffers } from './filters.ts'
import { formatHeadline, formatMoney, formatValue } from './format.ts'
import { scoreLevel, toOffer, type Offer } from './offer.ts'
import { samokatOffers } from '../api/offer.mocks.ts'

const NOW = new Date('2026-12-08T14:00:00Z')
const BASE_OFFER = toOffer(samokatOffers(NOW)[0]!)

function makeV1Offer(overrides: Partial<Offer>): Offer {
  return {
    ...BASE_OFFER,
    source: null,
    ...overrides,
  }
}

describe('v1 domain adaptations', () => {
  it('maps scoreLevel from checkStatus when score is null', () => {
    expect(
      scoreLevel({
        isEnded: false,
        verification: { ...BASE_OFFER.verification, score: null, checkStatus: 'applied' },
      }),
    ).toBe('high')
    expect(
      scoreLevel({
        isEnded: false,
        verification: { ...BASE_OFFER.verification, score: null, checkStatus: 'rejected' },
      }),
    ).toBe('low')
    expect(
      scoreLevel({
        isEnded: false,
        verification: { ...BASE_OFFER.verification, score: null, checkStatus: 'inconclusive' },
      }),
    ).toBe('unknown')
  })

  it('supports reliableOnly with checkStatus=applied and excludes unknown customer when filtered', () => {
    const applied = makeV1Offer({
      id: 'applied',
      conditions: { ...BASE_OFFER.conditions, customerType: 'unknown', platform: 'unknown', stackableWith: null },
      verification: { ...BASE_OFFER.verification, score: null, checkStatus: 'applied' },
    })
    const rejected = makeV1Offer({
      id: 'rejected',
      conditions: { ...BASE_OFFER.conditions, customerType: 'new', stackableWith: null },
      verification: { ...BASE_OFFER.verification, score: null, checkStatus: 'rejected' },
    })

    expect(viewOffers([applied, rejected], { reliableOnly: true }).active.map((o) => o.id)).toEqual(['applied'])
    expect(viewOffers([applied, rejected], {}).allLow).toBe(false)
    expect(viewOffers([rejected], {}).allLow).toBe(true)
    expect(viewOffers([applied, rejected], { customer: 'new' }).active.map((o) => o.id)).toEqual(['rejected'])
  })

  it('summarizeOffers prefers fixed, then percent, then labeled offer', () => {
    const fixed = makeV1Offer({
      id: 'fix',
      value: { amount: 500, currency: 'RUB', kind: 'fixed', durationDays: null, label: null },
    })
    const percent = makeV1Offer({
      id: 'pct',
      value: { amount: 15, currency: null, kind: 'percent', durationDays: null, label: null },
    })
    const shipping = makeV1Offer({
      id: 'ship',
      value: { amount: 0, currency: null, kind: 'fixed', durationDays: null, label: 'Бесплатная доставка' },
    })

    expect(summarizeOffers([shipping, percent, fixed]).bestValue).toBe('−500\u00a0₽')
    expect(summarizeOffers([shipping, percent]).bestValue).toBe('−15%')
    expect(summarizeOffers([shipping]).bestValue).toBe('Бесплатная доставка')
  })

  it('formats decimal values, foreign minOrderCurrency, and skips stackable/unknown conditions', () => {
    expect(formatMoney(12.5, 'USD')).toContain('12,5')
    expect(formatValue({ amount: 12.5, currency: null, kind: 'percent', durationDays: null, label: null })).toBe(
      '−12,5%',
    )

    const offer = makeV1Offer({
      value: { amount: 10, currency: null, kind: 'percent', durationDays: null, label: null },
      conditions: {
        ...BASE_OFFER.conditions,
        minOrder: 25.5,
        minOrderCurrency: 'USD',
        customerType: 'unknown',
        platform: 'unknown',
        stackableWith: null,
      },
      expiresAt: null,
    })

    expect(formatHeadline(offer)).toContain('25,5')
    const texts = buildConditions(offer, NOW).map((item) => item.text)
    expect(texts.some((text) => text.includes('Не суммируется'))).toBe(false)
    expect(texts.some((text) => text.includes('приложении') || text.includes('сайте'))).toBe(false)
    expect(texts.some((text) => text.startsWith('От '))).toBe(true)
  })
})
