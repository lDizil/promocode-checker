import { describe, expect, it } from 'vitest'

import {
  buildMerchantPatch,
  hasMerchantEditErrors,
  isValidHttpUrl,
  merchantToDraft,
  validateMerchantDraft,
} from './merchant-patch.ts'

const INITIAL = {
  name: 'Самокат',
  siteUrl: 'https://samokat.ru',
  description: 'Быстрая доставка продуктов',
}

describe('merchant-patch validation & diff builder', () => {
  it('validates HTTP(S) URLs strictly matching backend editor.go', () => {
    expect(isValidHttpUrl('https://samokat.ru/promo?a=1')).toBe(true)
    expect(isValidHttpUrl('http://localhost:8080')).toBe(true)

    expect(isValidHttpUrl('ftp://samokat.ru')).toBe(false)
    expect(isValidHttpUrl('javascript:alert(1)')).toBe(false)
    expect(isValidHttpUrl('https://user:pass@samokat.ru')).toBe(false)
    expect(isValidHttpUrl('https://samokat.ru\\evil')).toBe(false)
    expect(isValidHttpUrl('not-a-url')).toBe(false)
    expect(isValidHttpUrl('')).toBe(false)
  })

  it('rejects empty name, invalid URL, and oversized description', () => {
    const errors = validateMerchantDraft({
      name: '   ',
      siteUrl: 'https://user@samokat.ru',
      description: 'a'.repeat(4001),
    })
    expect(hasMerchantEditErrors(errors)).toBe(true)
    expect(errors.name).toBeDefined()
    expect(errors.siteUrl).toBeDefined()
    expect(errors.description).toBeDefined()

    const ok = validateMerchantDraft(merchantToDraft(INITIAL))
    expect(hasMerchantEditErrors(ok)).toBe(false)
  })

  it('builds minimal diff patch and sends null when description is cleared', () => {
    expect(buildMerchantPatch(INITIAL, merchantToDraft(INITIAL))).toBeNull()

    expect(
      buildMerchantPatch(INITIAL, {
        ...merchantToDraft(INITIAL),
        name: '  Самокат Плюс  ',
      }),
    ).toEqual({ name: 'Самокат Плюс' })

    expect(
      buildMerchantPatch(INITIAL, {
        ...merchantToDraft(INITIAL),
        description: '   ',
      }),
    ).toEqual({ description: null })
  })
})
