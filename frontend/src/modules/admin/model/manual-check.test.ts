import { describe, expect, it } from 'vitest'

import { manualCheckRequestDto } from '../api/admin.dto.ts'
import {
  buildManualCheckRequest,
  createEmptyManualCheckDraft,
  hasManualCheckErrors,
  validateManualCheckDraft,
} from './manual-check.ts'

describe('manual-check validation & request builder', () => {
  it('rejects future checked_at timestamps and unpaired min_order fields', () => {
    const fixedNow = Date.parse('2026-12-15T12:00:00Z')
    const futureDraft = {
      ...createEmptyManualCheckDraft(),
      checkedAt: '2027-01-10T10:00',
      minOrderMajor: '1500',
      minOrderCurrency: '',
    }
    const errors = validateManualCheckDraft(futureDraft, fixedNow)
    expect(hasManualCheckErrors(errors)).toBe(true)
    expect(errors.checkedAt).toMatch(/в будущем/i)
    expect(errors.minOrderCurrency).toBeDefined()
  })

  it('builds strict ManualCheckRequestDto with optional discount, min_order_minor, reason_code, and notes', () => {
    const fixedNow = Date.parse('2026-12-15T12:00:00Z')
    const draft = {
      ...createEmptyManualCheckDraft({ customerType: 'new', platform: 'app' }),
      status: 'rejected' as const,
      includeDiscount: true,
      discountKind: 'fixed' as const,
      discountValue: '300',
      discountCurrency: 'rub',
      discountDurationDays: '',
      discountLabel: 'Скидка 300 ₽',
      minOrderMajor: '1600.50',
      minOrderCurrency: 'rub',
      conditionsNote: '  Требуется заказ от 1600.50 ₽  ',
      reasonCode: '  min_order  ',
      note: '  Проверено вручную в мобильном приложении  ',
    }

    const errors = validateManualCheckDraft(draft, fixedNow)
    expect(hasManualCheckErrors(errors)).toBe(false)

    const payload = manualCheckRequestDto.parse(buildManualCheckRequest(draft))
    expect(payload).toEqual({
      status: 'rejected',
      customer_type: 'new',
      platform: 'app',
      discount: {
        kind: 'fixed',
        value: '300',
        currency: 'RUB',
        label: 'Скидка 300 ₽',
      },
      min_order_minor: 160050,
      min_order_currency: 'RUB',
      conditions_note: 'Требуется заказ от 1600.50 ₽',
      reason_code: 'min_order',
      note: 'Проверено вручную в мобильном приложении',
    })
  })
})
