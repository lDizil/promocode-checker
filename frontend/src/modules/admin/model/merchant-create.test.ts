import { describe, expect, it } from 'vitest'

import { createMerchantRequestDto } from '../api/admin.dto.ts'
import {
  buildCreateMerchantRequest,
  createEmptyMerchantDraft,
  hasCreateMerchantErrors,
  isValidMerchantLogoUrl,
  validateCreateMerchantDraft,
} from './merchant-create.ts'

describe('merchant-create validation & request builder', () => {
  it('accepts safe HTTP(S) and relative /path logo URLs while rejecting //protocol-relative or credentials', () => {
    expect(isValidMerchantLogoUrl('https://cdn.example.ru/logo.svg')).toBe(true)
    expect(isValidMerchantLogoUrl('/brands/samokat.svg')).toBe(true)
    expect(isValidMerchantLogoUrl('//evil.example/logo.svg')).toBe(false)
    expect(isValidMerchantLogoUrl('https://user:pass@example.ru/logo.svg')).toBe(false)
    expect(isValidMerchantLogoUrl('javascript:alert(1)')).toBe(false)
  })

  it('validates required fields, FAQ completeness, and builds strict CreateMerchantRequestDto', () => {
    const empty = createEmptyMerchantDraft()
    const emptyErrors = validateCreateMerchantDraft(empty)
    expect(hasCreateMerchantErrors(emptyErrors)).toBe(true)
    expect(emptyErrors.name).toBeDefined()
    expect(emptyErrors.siteUrl).toBeDefined()

    const incompleteFaq = {
      ...createEmptyMerchantDraft('Selectel'),
      siteUrl: 'https://selectel.ru',
      faq: [{ id: '1', question: 'Как активировать грант?', answer: '   ' }],
    }
    expect(validateCreateMerchantDraft(incompleteFaq).faq).toMatch(/вопрос, и ответ/i)

    const validDraft = {
      ...createEmptyMerchantDraft('  Selectel Cloud  '),
      siteUrl: '  https://selectel.ru/promo  ',
      description: '  Облачный провайдер и дата-центры  ',
      category: 'free/cloud',
      logoUrl: '/brands/selectel.svg',
      featured: true,
      howToApplyText: ' Зарегистрируйте аккаунт \n\n Введите промокод в биллинге ',
      faq: [
        {
          id: '1',
          question: '  Нужна ли карта? ',
          answer: ' Да, требуется карта банка РФ для верификации. ',
        },
      ],
      visible: true,
      verificationEnabled: false,
    }

    const errors = validateCreateMerchantDraft(validDraft)
    expect(hasCreateMerchantErrors(errors)).toBe(false)

    const payload = createMerchantRequestDto.parse(buildCreateMerchantRequest(validDraft))
    expect(payload).toEqual({
      name: 'Selectel Cloud',
      site_url: 'https://selectel.ru/promo',
      description: 'Облачный провайдер и дата-центры',
      category: 'free/cloud',
      logo_url: '/brands/selectel.svg',
      featured: true,
      how_to_apply: ['Зарегистрируйте аккаунт', 'Введите промокод в биллинге'],
      faq: [{ question: 'Нужна ли карта?', answer: 'Да, требуется карта банка РФ для верификации.' }],
      visible: true,
      verification_enabled: false,
    })

    const withSlugDraft = {
      ...createEmptyMerchantDraft('Яндекс Лавка'),
      slug: '  yandex-lavka  ',
      siteUrl: 'https://lavka.yandex.ru',
    }
    expect(hasCreateMerchantErrors(validateCreateMerchantDraft(withSlugDraft))).toBe(false)
    expect(createMerchantRequestDto.parse(buildCreateMerchantRequest(withSlugDraft)).slug).toBe('yandex-lavka')

    const invalidSlugDraft = {
      ...withSlugDraft,
      slug: 'Yandex Lavka!',
    }
    expect(validateCreateMerchantDraft(invalidSlugDraft).slug).toBeDefined()
  })

  it('restricts merchant category to canonical slugs while allowing optional empty or explicit legacy slug', () => {
    const base = {
      ...createEmptyMerchantDraft('Selectel'),
      siteUrl: 'https://selectel.ru',
    }

    expect(validateCreateMerchantDraft({ ...base, category: '' }).category).toBeUndefined()
    expect(buildCreateMerchantRequest({ ...base, category: '' }).category).toBeUndefined()
    expect(validateCreateMerchantDraft({ ...base, category: 'other' }).category).toBeUndefined()
    expect(validateCreateMerchantDraft({ ...base, category: 'free/students' }).category).toBeUndefined()
    expect(validateCreateMerchantDraft({ ...base, category: 'my-arbitrary-cat' }).category).toMatch(/из списка/i)
    expect(
      validateCreateMerchantDraft(
        { ...base, category: 'legacy-electronics' },
        { allowedLegacyCategory: 'legacy-electronics' },
      ).category,
    ).toBeUndefined()
  })
})
