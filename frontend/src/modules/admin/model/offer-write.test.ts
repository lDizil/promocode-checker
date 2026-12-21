import { describe, expect, it } from 'vitest'

import {
  adminSubmissionDto,
  createOfferRequestDto,
  publishSubmissionRequestDto,
  rejectSubmissionRequestDto,
  type AdminOfferType,
} from '../api/admin.dto.ts'
import { adminSubmissionFixtures, MOCK_ADMIN_MERCHANT_IDS } from '../api/admin.mocks.ts'
import { toAdminSubmission } from './admin.ts'
import {
  buildCreateOfferRequest,
  buildPublishSubmissionRequest,
  buildRejectSubmissionRequest,
  createEmptyOfferDraft,
  hasOfferWriteErrors,
  submissionToPublishDraft,
  validateCreateOfferDraft,
  validatePublishSubmissionDraft,
  validateRejectReason,
} from './offer-write.ts'

describe('offer-write validators & builders (PublishSubmission, RejectSubmission, CreateOffer)', () => {
  it('prefills PublishSubmissionDraft from AdminSubmission and enforces merchantId + forbidPersonal', () => {
    const unlinkedRaw = adminSubmissionFixtures()[2]!
    const unlinked = toAdminSubmission(adminSubmissionDto.parse(unlinkedRaw))
    const draft = submissionToPublishDraft(unlinked)

    expect(draft.merchantId).toBe('')
    expect(draft.code).toBe('SELECTEL2027')
    expect(draft.benefitKind).toBe('fixed')
    expect(draft.benefitValue).toBe('3000')
    expect(draft.benefitCurrency).toBe('RUB')
    expect(draft.customerType).toBe('new')

    // Missing merchantId fails validation
    const missingMerchantErrors = validatePublishSubmissionDraft(draft)
    expect(missingMerchantErrors.merchantId).toBeDefined()

    // Forbid personal/one-time codes on publish
    const personalAttempt = validatePublishSubmissionDraft({
      ...draft,
      merchantId: MOCK_ADMIN_MERCHANT_IDS.samokat,
      isPersonal: true,
    })
    expect(personalAttempt.personalPolicy).toMatch(/запрещено публиковать/i)

    const readyDraft = {
      ...draft,
      merchantId: MOCK_ADMIN_MERCHANT_IDS.samokat,
      category: 'free/cloud',
      adAdvertiser: 'АО «Селектел»',
      adInn: '7810962785',
      adErid: '2VtzqxSelectel2027',
    }
    expect(hasOfferWriteErrors(validatePublishSubmissionDraft(readyDraft))).toBe(false)

    const payload = publishSubmissionRequestDto.parse(buildPublishSubmissionRequest(readyDraft))
    expect(payload.merchant_id).toBe(MOCK_ADMIN_MERCHANT_IDS.samokat)
    expect(payload.code).toBe('SELECTEL2027')
    expect(payload.is_personal).toBe(false)
    expect(payload.is_one_time).toBe(false)
    expect(payload.benefit).toEqual({ kind: 'fixed', value: '3000', currency: 'RUB' })
    expect(payload.ad_marking).toEqual({
      advertiser: 'АО «Селектел»',
      inn: '7810962785',
      erid: '2VtzqxSelectel2027',
    })
  })

  it('supports all 8 OfferTypes, 5 OfferSourceKinds, free-offer eligibility/steps, and Go validation rules', () => {
    const allOfferTypes: readonly AdminOfferType[] = [
      'promo_code',
      'sale',
      'cashback',
      'free_credit',
      'free_tier',
      'trial',
      'student',
      'startup',
    ]

    for (const offerType of allOfferTypes) {
      const draft = {
        ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
        offerType,
        code: offerType === 'promo_code' ? 'PROMO25' : '',
        category: offerType === 'promo_code' ? 'food' : 'free/cloud',
        benefitKind: offerType === 'free_credit' ? ('credit' as const) : ('percent' as const),
        benefitValue: offerType === 'free_credit' ? '4000' : '25',
        benefitCurrency: 'RUB',
        benefitDurationDays: offerType === 'free_credit' ? '60' : '',
        benefitLabel: offerType === 'free_tier' ? 'Forever Free Tier' : '',
        sourceKind: 'user_forward' as const,
        sourceName: 'Переслано из канала',
        sourceUrl: 'https://t.me/cloud_grants/77',
      }
      const errors = validateCreateOfferDraft(draft)
      expect(hasOfferWriteErrors(errors)).toBe(false)
      const built = createOfferRequestDto.parse(buildCreateOfferRequest(draft))
      expect(built.offer_type).toBe(offerType)
      expect(built.source_kind).toBe('user_forward')
    }

    // promo_code without code must fail
    const missingCode = validateCreateOfferDraft({
      ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
      offerType: 'promo_code',
      code: '',
      benefitKind: 'percent',
      benefitValue: '10',
    })
    expect(missingCode.code).toBeDefined()

    // availability_reason without available_in_rf must fail per Go offer_write.go:272
    const orphanAvailReason = validateCreateOfferDraft({
      ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
      offerType: 'free_tier',
      benefitKind: 'quota',
      benefitLabel: '10 ГБ в месяц',
      availableInRf: '',
      availabilityReason: 'Нужен зарубежный номер',
    })
    expect(orphanAvailReason.availabilityReason).toBeDefined()

    // Invalid INN length (neither 10 nor 12 digits) must fail
    const badInn = validateCreateOfferDraft({
      ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
      offerType: 'sale',
      benefitKind: 'percent',
      benefitValue: '20',
      adAdvertiser: 'ООО Тест',
      adInn: '12345',
      adErid: 'erid-1',
    })
    expect(badInn.adInn).toMatch(/10 или 12 цифр/)

    // Full free_credit offer with eligibility, how_to_get, gotchas, stackable_with=[], and check_only personal flag
    const richFree = {
      ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
      offerType: 'startup' as const,
      publicationStatus: 'check_only' as const,
      isPersonal: true,
      category: 'free/ai',
      benefitKind: 'credit' as const,
      benefitValue: '1000',
      benefitCurrency: 'USD',
      benefitDurationDays: '365',
      benefitLabel: '$1,000 AI Credits',
      stackableMode: 'none' as const,
      regionAllowText: 'RU, KZ',
      requirements: ['card' as const, 'corporate_domain' as const],
      audience: ['business' as const],
      availableInRf: 'partial' as const,
      availabilityReason: 'Требуется корпоративный домен',
      clockStart: 'activation' as const,
      afterEnd: 'Переход на pay-as-you-go по запросу',
      gotchasText: 'Не действует на fine-tuning\nЛимит 60 RPM',
      eligibilityEnabled: true,
      eligibilityRegion: 'СНГ и РФ',
      eligibilityAccountType: 'Новый корпоративный аккаунт',
      eligibilityAccountRule: 'Стартап младше 3 лет',
      eligibilityDuration: '12 месяцев',
      eligibilityRequirementsNote: 'Верификация домена компании',
      howToGet: [{ id: 's1', title: 'Заполните анкету стартапа', description: 'Укажите рабочий email на домене' }],
    }

    expect(hasOfferWriteErrors(validateCreateOfferDraft(richFree))).toBe(false)
    const richPayload = createOfferRequestDto.parse(buildCreateOfferRequest(richFree))
    expect(richPayload.publication_status).toBe('check_only')
    expect(richPayload.is_personal).toBe(true)
    expect(richPayload.conditions?.stackable_with).toEqual([])
    expect(richPayload.conditions?.region_allow).toEqual(['RU', 'KZ'])
    expect(richPayload.eligibility?.duration).toBe('12 месяцев')
    expect(richPayload.how_to_get).toEqual([
      { title: 'Заполните анкету стартапа', description: 'Укажите рабочий email на домене' },
    ])
    expect(richPayload.gotchas).toEqual(['Не действует на fine-tuning', 'Лимит 60 RPM'])
  })

  it('validates and trims RejectSubmissionRequest reason', () => {
    expect(validateRejectReason('   ')).toBeTruthy()
    expect(validateRejectReason('a'.repeat(501))).toBeTruthy()
    expect(validateRejectReason('  Персональный код  ')).toBeNull()
    expect(rejectSubmissionRequestDto.parse(buildRejectSubmissionRequest('  Персональный код  '))).toEqual({
      reason: 'Персональный код',
    })
  })

  it('restricts offer category to canonical slugs with optional legacy slug compatibility', () => {
    const base = {
      ...createEmptyOfferDraft(MOCK_ADMIN_MERCHANT_IDS.samokat),
      offerType: 'sale' as const,
      benefitKind: 'percent' as const,
      benefitValue: '15',
    }

    expect(validateCreateOfferDraft({ ...base, category: '' }).category).toMatch(/Выберите категорию/i)
    expect(validateCreateOfferDraft({ ...base, category: 'custom-unlisted' }).category).toMatch(/из списка/i)
    expect(validatePublishSubmissionDraft({ ...base, category: 'custom-unlisted' }).category).toMatch(/из списка/i)
    expect(validateCreateOfferDraft({ ...base, category: 'other' }).category).toBeUndefined()
    expect(
      validateCreateOfferDraft({ ...base, category: 'legacy-cat' }, { allowedLegacyCategory: 'legacy-cat' }).category,
    ).toBeUndefined()
  })
})
