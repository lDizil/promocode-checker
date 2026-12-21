import { http, HttpResponse } from 'msw'

import { minorToMajor, type V1Benefit, type V1PromoCode } from '@/common/catalog-v1.ts'

import { getAdminCategoryTitle, isFreeOfferType } from '../model/admin.ts'
import { isFarmCapabilityReady, toAdminFarmCapabilityMerchant } from '../model/farm-check.ts'
import type {
  AdminFarmCheckDiscountDto,
  AdminFarmCheckDto,
  AdminMerchantDto,
  AdminOfferDto,
  AdminOfferPublicationStatus,
  AdminOfferSourceKind,
  AdminOfferType,
  AdminSubmissionDto,
  AdminVerificationCapabilitiesDto,
  CreateMerchantRequestDto,
  CreateOfferRequestDto,
  FarmCustomerType,
  FarmPlatform,
  ManualCheckRequestDto,
  ManualCheckResponseDto,
  MerchantFaqItemDto,
  MerchantPatchDto,
  OfferBenefitInputDto,
  OfferConditionsInputDto,
  PromoCodePatchDto,
  PublishSubmissionRequestDto,
  RejectSubmissionRequestDto,
  StartAdminFarmCheckRequestDto,
} from './admin.dto.ts'

export const DEMO_ADMIN_TOKEN = 'demo-admin-token'
export const DEMO_EDITOR_TOKEN = 'demo-editor-token'

export const MOCK_ADMIN_MERCHANT_IDS = {
  samokat: '11111111-1111-4111-8111-111111111101',
  yandexEda: '11111111-1111-4111-8111-111111111102',
  ozon: '11111111-1111-4111-8111-111111111103',
  wildberries: '11111111-1111-4111-8111-111111111104',
  archivedShop: '11111111-1111-4111-8111-111111111105',
} as const

export const MOCK_ADMIN_OFFER_IDS = {
  samokat300: '22222222-2222-4222-8222-222222222201',
  fresh15: '22222222-2222-4222-8222-222222222202',
  freeship: '22222222-2222-4222-8222-222222222203',
  eda20: '22222222-2222-4222-8222-222222222204',
  wb10: '22222222-2222-4222-8222-222222222205',
  freeCredit: '22222222-2222-4222-8222-222222222206',
  endedCashback: '22222222-2222-4222-8222-222222222207',
} as const

export const MOCK_ADMIN_SUBMISSION_IDS = {
  samokatPending: '33333333-3333-4333-8333-333333333301',
  personalSuspected: '33333333-3333-4333-8333-333333333302',
  unlinkedMerchant: '33333333-3333-4333-8333-333333333303',
} as const

export interface MockFarmCheckTiming {
  queuedPollsBeforeRunning: number
  runningPollsBeforeTerminal: number
}

export interface MockFarmErrorOverride {
  status: number
  error: string
}

interface MerchantPublicMeta {
  categorySlug: string
  logoUrl: string | null
  featured: boolean
  howToApply: string[]
  faq: MerchantFaqItemDto[]
}

interface StoredMockOffer {
  dto: AdminOfferDto
  publicationStatus: AdminOfferPublicationStatus
  isPersonal?: boolean
  isOneTime?: boolean
}

interface StoredMockFarmCheck {
  dto: AdminFarmCheckDto
  pollCount: number
}

interface MockAdminState {
  merchants: AdminMerchantDto[]
  merchantMeta: Record<string, MerchantPublicMeta>
  promoCodes: V1PromoCode[]
  offers: StoredMockOffer[]
  submissions: AdminSubmissionDto[]
  farmChecks: Map<string, StoredMockFarmCheck>
  farmCapabilities: AdminVerificationCapabilitiesDto
  farmCheckTiming: MockFarmCheckTiming
  farmStartError: MockFarmErrorOverride | null
  farmPollError: MockFarmErrorOverride | null
  nextSeq: number
}

function categoryTitleForSlug(slug: string): string {
  return getAdminCategoryTitle(slug)
}

function nextUuid(prefixDigit: '1' | '2' | '4', seq: number): string {
  const tail = String(seq).padStart(12, '0')
  return `${prefixDigit.repeat(8)}-${prefixDigit.repeat(4)}-4${prefixDigit.repeat(3)}-8${prefixDigit.repeat(3)}-${tail}`
}

function benefitInputToOfferValue(benefit: OfferBenefitInputDto): AdminOfferDto['value'] {
  const rawNum = benefit.value ? Number.parseFloat(benefit.value) : 0
  const amount = Number.isFinite(rawNum) ? rawNum : 0
  if (benefit.kind === 'free_shipping') {
    return {
      kind: 'fixed',
      amount: 0,
      value: null,
      currency: null,
      duration_days: benefit.duration_days ?? null,
      label: benefit.label ?? 'Бесплатная доставка',
    }
  }
  return {
    kind: benefit.kind,
    amount,
    value: benefit.value ?? null,
    currency: benefit.kind === 'percent' ? null : (benefit.currency ?? (benefit.kind === 'quota' ? null : 'RUB')),
    duration_days: benefit.duration_days ?? null,
    label: benefit.label ?? null,
  }
}

function benefitInputToV1Benefit(benefit: OfferBenefitInputDto): V1Benefit {
  if (benefit.kind === 'free_shipping') {
    return { kind: 'free_shipping' }
  }
  if (benefit.kind === 'percent') {
    return { kind: 'percent', value: benefit.value ?? '10' }
  }
  return {
    kind: 'fixed',
    value: benefit.value ?? '100',
    currency: benefit.currency ?? 'RUB',
  }
}

function defaultOfferTitle(type: AdminOfferType, benefit: OfferBenefitInputDto): string {
  if (benefit.label && benefit.label.trim() !== '') return benefit.label.trim()
  if (benefit.kind === 'free_shipping') return 'Бесплатная доставка'
  if (benefit.kind === 'percent') return `Скидка ${benefit.value ?? '0'}%`
  if (benefit.kind === 'credit') {
    return `Грант ${benefit.value ?? '0'} ${benefit.currency ?? 'RUB'}`
  }
  if (benefit.kind === 'quota') {
    return `Квота ${benefit.value ?? ''}`.trim()
  }
  if (type === 'cashback') {
    return `Кешбэк ${benefit.value ?? '0'} ${benefit.currency ?? 'RUB'}`
  }
  return `Скидка ${benefit.value ?? '0'} ${benefit.currency ?? 'RUB'}`
}

function conditionsInputToOfferConditions(input?: OfferConditionsInputDto | null): AdminOfferDto['conditions'] {
  const minMinor = input?.min_order_minor ?? null
  const minCurr = input?.min_order_currency ?? null
  const minMajor = minMinor !== null && minCurr !== null ? minorToMajor(minMinor, minCurr) : null
  return {
    customer_type: input?.customer_type ?? 'unknown',
    platform: input?.platform ?? 'unknown',
    min_order: minMajor,
    min_order_minor: minMinor,
    min_order_currency: minCurr,
    categories_include: input?.include_products ?? [],
    categories_exclude: input?.exclude_products ?? [],
    stackable_with: input?.stackable_with === undefined ? null : input.stackable_with,
    region_allow: input?.region_allow ?? [],
    region_deny: input?.region_deny ?? [],
    requirements: input?.requirements ?? [],
  }
}

function buildOfferFromPromoSeed(
  promo: V1PromoCode,
  merchant: AdminMerchantDto,
  meta: MerchantPublicMeta,
  extra?: {
    sourceKind?: AdminOfferSourceKind
    sourceName?: string | null
    adMarking?: AdminOfferDto['ad_marking']
    score?: number | null
    success7d?: number
    fail7d?: number
  },
): AdminOfferDto {
  const rawVal = promo.benefit.value ? Number.parseFloat(promo.benefit.value) : 0
  const amount = Number.isFinite(rawVal) ? rawVal : 0
  const minMinor = promo.conditions.min_order_minor ?? null
  const minCurr = promo.conditions.min_order_currency ?? null
  const minMajor = minMinor !== null && minCurr !== null ? minorToMajor(minMinor, minCurr) : null

  return {
    id: promo.id,
    type: 'promo_code',
    merchant_id: merchant.id,
    merchant: {
      id: merchant.id,
      slug: merchant.id,
      name: merchant.name,
      site_url: merchant.site_url,
      logo_url: meta.logoUrl,
    },
    title:
      promo.benefit.kind === 'percent'
        ? `Скидка ${amount}%`
        : promo.benefit.kind === 'fixed'
          ? `Скидка ${amount} ${promo.benefit.currency ?? 'RUB'}`
          : 'Бесплатная доставка',
    description_short: null,
    mechanic_text: promo.benefit.kind === 'free_shipping' ? 'Бесплатная доставка при заказе' : null,
    code: promo.code,
    category: categoryTitleForSlug(promo.category),
    category_slug: promo.category,
    value: {
      kind: promo.benefit.kind === 'percent' ? 'percent' : 'fixed',
      amount,
      value: promo.benefit.value ?? null,
      currency: promo.benefit.kind === 'fixed' ? (promo.benefit.currency ?? 'RUB') : null,
      duration_days: null,
      label: promo.benefit.kind === 'free_shipping' ? 'Бесплатная доставка' : null,
    },
    conditions: {
      customer_type: promo.conditions.customer_type,
      platform: promo.conditions.platform,
      min_order: minMajor,
      min_order_minor: minMinor,
      min_order_currency: minCurr,
      categories_include: promo.conditions.include_products ?? [],
      categories_exclude: promo.conditions.exclude_products ?? [],
      stackable_with: null,
      region_allow: [],
      region_deny: [],
      requirements: [],
    },
    availability: { status: 'yes', reason: null },
    starts_at: promo.valid_from ?? null,
    expires_at: promo.valid_until ?? null,
    ended_at: null,
    clock_start: null,
    after_end: null,
    gotchas: [],
    eligibility: null,
    how_to_get: [],
    fail_reasons: [],
    audience: ['individual'],
    source: {
      kind: extra?.sourceKind ?? 'official_page',
      name: extra?.sourceName ?? merchant.name,
      url: promo.source_url ?? merchant.site_url,
      seen_at: '2026-12-10T10:00:00Z',
    },
    apply_url: promo.apply_url,
    target_url: promo.apply_url,
    ad_marking: extra?.adMarking ?? null,
    verification: {
      last_checked_at: promo.latest_check?.finished_at ?? null,
      method: promo.latest_check ? 'manual' : null,
      score: extra?.score !== undefined ? extra.score : promo.latest_check?.status === 'applied' ? 92 : null,
      success_7d: extra?.success7d ?? (promo.latest_check?.status === 'applied' ? 14 : 0),
      fail_7d: extra?.fail7d ?? 1,
      check_status: promo.latest_check?.status ?? null,
      check_context: promo.latest_check
        ? {
            customer_type: promo.latest_check.context.customer_type ?? null,
            platform: promo.latest_check.context.platform ?? null,
          }
        : null,
    },
    verification_enabled: promo.verification_enabled,
    ...(promo.verification_enabled ? {} : { verification_message: 'Проверка временно недоступна' }),
    lifecycle: 'active',
    changed_note: null,
    history: [
      {
        id: '44444444-4444-4444-8444-444444444401',
        date: '2026-12-01T10:00:00Z',
        event_type: 'created',
        title: 'Оффер добавлен в каталог',
        description: null,
        state: 'current',
      },
    ],
  }
}

function createInitialState(): MockAdminState {
  const merchants: AdminMerchantDto[] = [
    {
      id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      slug: 'samokat',
      name: 'Самокат',
      site_url: 'https://samokat.ru',
      description: 'Доставка продуктов и товаров для дома за 15–30 минут.',
      visibility_status: 'visible',
      visible: true,
      effective_visible: true,
      verification_enabled: true,
      effective_verification_enabled: true,
      promo_code_count: 3,
      promo_check_count: 18,
    },
    {
      id: MOCK_ADMIN_MERCHANT_IDS.yandexEda,
      slug: 'yandex-eda',
      name: 'Яндекс Еда',
      site_url: 'https://eda.yandex.ru',
      description: 'Рестораны и магазины с доставкой по городу.',
      visibility_status: 'visible',
      visible: true,
      effective_visible: true,
      verification_enabled: false,
      effective_verification_enabled: false,
      verification_message: 'Проверка временно недоступна',
      promo_code_count: 2,
      promo_check_count: 9,
    },
    {
      id: MOCK_ADMIN_MERCHANT_IDS.ozon,
      slug: 'ozon',
      name: 'Ozon',
      site_url: 'https://www.ozon.ru',
      description: 'Крупный маркетплейс с промокодами на электронику и товары для дома.',
      visibility_status: 'hidden',
      visible: false,
      effective_visible: false,
      verification_enabled: true,
      effective_verification_enabled: true,
      promo_code_count: 4,
      promo_check_count: 14,
    },
    {
      id: MOCK_ADMIN_MERCHANT_IDS.wildberries,
      slug: 'wildberries',
      name: 'Wildberries',
      site_url: 'https://www.wildberries.ru',
      visibility_status: 'visible',
      visible: true,
      effective_visible: true,
      verification_enabled: true,
      effective_verification_enabled: true,
      promo_code_count: 2,
      promo_check_count: 6,
    },
    {
      id: MOCK_ADMIN_MERCHANT_IDS.archivedShop,
      name: 'Старый магазин',
      site_url: 'https://legacy-shop.example',
      description: 'Архивный партнёр — история проверок сохранена для аналитики.',
      visibility_status: 'archived',
      visible: false,
      effective_visible: false,
      verification_enabled: false,
      effective_verification_enabled: false,
      verification_message: 'Проверка временно недоступна',
      archived_at: '2026-11-20T11:30:00Z',
      promo_code_count: 5,
      promo_check_count: 42,
    },
  ]

  const merchantMeta: Record<string, MerchantPublicMeta> = {
    [MOCK_ADMIN_MERCHANT_IDS.samokat]: {
      categorySlug: 'food',
      logoUrl: null,
      featured: true,
      howToApply: ['Соберите корзину в приложении', 'Введите код на экране оплаты'],
      faq: [],
    },
    [MOCK_ADMIN_MERCHANT_IDS.yandexEda]: {
      categorySlug: 'food',
      logoUrl: null,
      featured: true,
      howToApply: ['Добавьте блюда в корзину', 'Введите промокод перед оплатой'],
      faq: [],
    },
    [MOCK_ADMIN_MERCHANT_IDS.ozon]: {
      categorySlug: 'marketplaces',
      logoUrl: null,
      featured: true,
      howToApply: [],
      faq: [],
    },
    [MOCK_ADMIN_MERCHANT_IDS.wildberries]: {
      categorySlug: 'marketplaces',
      logoUrl: null,
      featured: false,
      howToApply: [],
      faq: [],
    },
    [MOCK_ADMIN_MERCHANT_IDS.archivedShop]: {
      categorySlug: 'other',
      logoUrl: null,
      featured: false,
      howToApply: [],
      faq: [],
    },
  }

  const promoCodes: V1PromoCode[] = [
    {
      id: MOCK_ADMIN_OFFER_IDS.samokat300,
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      code: 'SAMOKAT300',
      category: 'food',
      benefit: { kind: 'fixed', value: '300', currency: 'RUB' },
      conditions: {
        customer_type: 'new',
        platform: 'app',
        min_order_minor: 150000,
        min_order_currency: 'RUB',
        exclude_products: ['Алкоголь', 'Табак'],
      },
      valid_from: '2026-11-01T00:00:00Z',
      valid_until: '2026-12-31T20:59:00Z',
      apply_url: 'https://samokat.ru/promo/samokat300',
      source_url: 'https://samokat.ru',
      latest_check: {
        method: 'manual',
        status: 'applied',
        finished_at: '2026-12-12T10:15:00Z',
        context: { customer_type: 'new', platform: 'app' },
      },
      verification_enabled: true,
    },
    {
      id: MOCK_ADMIN_OFFER_IDS.fresh15,
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      code: 'FRESH15',
      category: 'food',
      benefit: { kind: 'percent', value: '15' },
      conditions: {
        customer_type: 'all',
        platform: 'both',
        min_order_minor: 200000,
        min_order_currency: 'RUB',
        include_products: ['Овощи и фрукты', 'Молочные продукты'],
      },
      apply_url: 'https://samokat.ru',
      latest_check: {
        method: 'manual',
        status: 'applied',
        finished_at: '2026-12-11T16:40:00Z',
        context: { customer_type: 'all', platform: 'web' },
      },
      verification_enabled: true,
    },
    {
      id: MOCK_ADMIN_OFFER_IDS.freeship,
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      code: 'FREESHIP',
      category: 'food',
      benefit: { kind: 'free_shipping' },
      conditions: {
        customer_type: 'unknown',
        platform: 'unknown',
      },
      apply_url: 'https://samokat.ru',
      verification_enabled: true,
    },
    {
      id: MOCK_ADMIN_OFFER_IDS.eda20,
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.yandexEda,
      code: 'EDA20',
      category: 'food',
      benefit: { kind: 'percent', value: '20' },
      conditions: {
        customer_type: 'new',
        platform: 'app',
        min_order_minor: 90000,
        min_order_currency: 'RUB',
      },
      apply_url: 'https://eda.yandex.ru',
      verification_enabled: false,
      verification_message: 'Проверка временно недоступна',
    },
    {
      id: MOCK_ADMIN_OFFER_IDS.wb10,
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.wildberries,
      code: 'WB10',
      category: 'marketplaces',
      benefit: { kind: 'percent', value: '10' },
      conditions: {
        customer_type: 'all',
        platform: 'both',
      },
      apply_url: 'https://www.wildberries.ru',
      verification_enabled: true,
    },
  ]

  const samokat = merchants[0]!
  const yandexEda = merchants[1]!
  const wildberries = merchants[3]!

  const offers: StoredMockOffer[] = [
    {
      publicationStatus: 'published',
      dto: buildOfferFromPromoSeed(promoCodes[0]!, samokat, merchantMeta[samokat.id]!, {
        sourceKind: 'partner_api',
        sourceName: 'Партнёрская сеть',
        adMarking: {
          advertiser: 'ООО «Умный ритейл»',
          inn: '7811657720',
          erid: '2VtzqvX9Samokat2026',
        },
        score: 94,
        success7d: 28,
        fail7d: 2,
      }),
    },
    {
      publicationStatus: 'published',
      dto: buildOfferFromPromoSeed(promoCodes[1]!, samokat, merchantMeta[samokat.id]!, {
        sourceKind: 'official_page',
        score: 88,
        success7d: 15,
        fail7d: 2,
      }),
    },
    {
      publicationStatus: 'published',
      dto: buildOfferFromPromoSeed(promoCodes[2]!, samokat, merchantMeta[samokat.id]!, {
        sourceKind: 'partner_channel',
        sourceName: 'Telegram Самокат',
        score: null,
        success7d: 0,
        fail7d: 0,
      }),
    },
    {
      publicationStatus: 'published',
      dto: buildOfferFromPromoSeed(promoCodes[3]!, yandexEda, merchantMeta[yandexEda.id]!, {
        sourceKind: 'user_submission',
        sourceName: null,
        score: 71,
        success7d: 5,
        fail7d: 2,
      }),
    },
    {
      publicationStatus: 'published',
      dto: buildOfferFromPromoSeed(promoCodes[4]!, wildberries, merchantMeta[wildberries.id]!, {
        sourceKind: 'user_forward',
        sourceName: 'Бот предложки',
        score: 82,
        success7d: 9,
        fail7d: 2,
      }),
    },
    {
      publicationStatus: 'published',
      dto: {
        id: MOCK_ADMIN_OFFER_IDS.freeCredit,
        type: 'free_credit',
        merchant_id: samokat.id,
        merchant: {
          id: samokat.id,
          slug: samokat.id,
          name: samokat.name,
          site_url: samokat.site_url,
          logo_url: null,
        },
        title: 'Грант 4 000 ₽ на облачную инфраструктуру партнёра',
        description_short: 'Стартовый бонусный баланс на 60 дней для новых аккаунтов из РФ.',
        mechanic_text: 'Начисляется после подтверждения российского номера телефона и привязки карты.',
        code: null,
        category: 'Облака и VPS',
        category_slug: 'free/cloud',
        value: {
          kind: 'credit',
          amount: 4000,
          value: '4000',
          currency: 'RUB',
          duration_days: 60,
          label: '4 000 ₽ на 60 дней',
        },
        conditions: {
          customer_type: 'new',
          platform: 'web',
          min_order: null,
          min_order_minor: null,
          min_order_currency: null,
          categories_include: ['Compute', 'Managed PostgreSQL'],
          categories_exclude: [],
          stackable_with: [],
          region_allow: ['RU'],
          region_deny: [],
          requirements: ['card', 'phone'],
        },
        availability: { status: 'yes', reason: null },
        starts_at: '2026-10-01T00:00:00Z',
        expires_at: null,
        ended_at: null,
        clock_start: 'activation',
        after_end: 'Ресурсы приостанавливаются без автоматического списания средств.',
        gotchas: ['Требуется тестовое списание 11 ₽ с мгновенным возвратом.'],
        eligibility: {
          region: 'Россия',
          account_type: 'Новый платёжный аккаунт',
          account_rule: 'Один стартовый грант на номер телефона и карту',
          duration: '60 дней с момента активации',
          requirements_note: 'Подходит для физлиц и ИП',
        },
        how_to_get: [
          {
            title: 'Создайте новый аккаунт',
            description: 'Подтвердите номер телефона и электронную почту.',
          },
          {
            title: 'Привяжите банковскую карту РФ',
            description: 'Грант активируется автоматически в разделе биллинга.',
          },
        ],
        fail_reasons: [],
        audience: ['individual', 'business'],
        source: {
          kind: 'official_page',
          name: 'Страница грантовой программы',
          url: 'https://samokat.ru',
          seen_at: '2026-12-12T08:30:00Z',
        },
        apply_url: 'https://samokat.ru',
        target_url: 'https://samokat.ru',
        ad_marking: null,
        verification: {
          last_checked_at: '2026-12-13T11:00:00Z',
          method: 'manual',
          score: 96,
          success_7d: 19,
          fail_7d: 0,
          check_status: 'applied',
          check_context: { customer_type: 'new', platform: 'web' },
        },
        verification_enabled: true,
        lifecycle: 'active',
        changed_note: null,
        history: [
          {
            id: '44444444-4444-4444-8444-444444444406',
            date: '2026-12-13T11:00:00Z',
            event_type: 'verified',
            title: 'Ручная проверка пройдена',
            description: 'Условия гранта актуальны',
            state: 'current',
          },
        ],
      },
    },
    {
      publicationStatus: 'published',
      dto: {
        id: MOCK_ADMIN_OFFER_IDS.endedCashback,
        type: 'cashback',
        merchant_id: wildberries.id,
        merchant: {
          id: wildberries.id,
          slug: wildberries.id,
          name: wildberries.name,
          site_url: wildberries.site_url,
          logo_url: null,
        },
        title: 'Кешбэк 10% при оплате через СБП',
        description_short: 'Сезонная акция с возвратом бонусных рублей.',
        mechanic_text: 'Кешбэк начисляется автоматически при выборе СБП.',
        code: null,
        category: 'Маркетплейсы',
        category_slug: 'marketplaces',
        value: {
          kind: 'percent',
          amount: 10,
          value: '10',
          currency: null,
          duration_days: null,
          label: 'Кешбэк 10%',
        },
        conditions: {
          customer_type: 'all',
          platform: 'both',
          min_order: 1000,
          min_order_minor: 100000,
          min_order_currency: 'RUB',
          categories_include: [],
          categories_exclude: [],
          stackable_with: null,
          region_allow: [],
          region_deny: [],
          requirements: [],
        },
        availability: { status: 'yes', reason: null },
        starts_at: '2026-11-01T00:00:00Z',
        expires_at: '2026-11-30T23:59:59Z',
        ended_at: '2026-12-01T00:00:00Z',
        clock_start: null,
        after_end: null,
        gotchas: [],
        eligibility: null,
        how_to_get: [],
        fail_reasons: [],
        audience: ['individual'],
        source: {
          kind: 'official_page',
          name: 'Wildberries',
          url: 'https://www.wildberries.ru',
          seen_at: '2026-11-01T10:00:00Z',
        },
        apply_url: 'https://www.wildberries.ru',
        target_url: 'https://www.wildberries.ru',
        ad_marking: null,
        verification: {
          last_checked_at: '2026-12-01T09:00:00Z',
          method: 'manual',
          score: 35,
          success_7d: 0,
          fail_7d: 4,
          check_status: 'rejected',
          check_context: { customer_type: 'all', platform: 'web' },
        },
        verification_enabled: true,
        lifecycle: 'ended',
        changed_note: 'Акция завершилась 1 декабря',
        history: [],
      },
    },
  ]

  const submissions: AdminSubmissionDto[] = [
    {
      id: MOCK_ADMIN_SUBMISSION_IDS.samokatPending,
      status: 'pending',
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      merchant_slug: MOCK_ADMIN_MERCHANT_IDS.samokat,
      submitted_merchant_name: 'Самокат',
      merchant_name: 'Самокат',
      code: 'ZIMA400',
      value: '400 ₽ на заказ продуктов',
      first_order_only: true,
      min_order: 1600,
      min_order_minor: 160000,
      categories_note: 'Готовая еда и выпечка',
      app_only: true,
      expires_at: '2027-01-31T23:59:59Z',
      source_kind: 'telegram',
      source_url: 'https://t.me/samokat_promo/1042',
      self_checked: 'yes',
      not_personal: true,
      is_personal_suspected: false,
      personal_flag_reason: null,
      rejection_reason: null,
      promo_code_id: null,
      moderated_at: null,
      created_at: '2026-12-14T09:15:00Z',
    },
    {
      id: MOCK_ADMIN_SUBMISSION_IDS.personalSuspected,
      status: 'pending',
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.wildberries,
      merchant_slug: MOCK_ADMIN_MERCHANT_IDS.wildberries,
      submitted_merchant_name: 'Wildberries',
      merchant_name: 'Wildberries',
      code: 'PERSONAL999',
      value: 'Персональный купон 500 ₽ только для вас',
      first_order_only: false,
      min_order: 2500,
      min_order_minor: 250000,
      categories_note: null,
      app_only: false,
      expires_at: null,
      source_kind: 'email',
      source_url: null,
      self_checked: 'no',
      not_personal: true,
      is_personal_suspected: true,
      personal_flag_reason: 'detected personal or one-time indicator: персональн',
      rejection_reason: null,
      promo_code_id: null,
      moderated_at: null,
      created_at: '2026-12-14T08:40:00Z',
    },
    {
      id: MOCK_ADMIN_SUBMISSION_IDS.unlinkedMerchant,
      status: 'pending',
      merchant_id: null,
      merchant_slug: null,
      submitted_merchant_name: 'Selectel Cloud',
      merchant_name: null,
      code: 'SELECTEL2027',
      value: '3000 ₽ на облачные серверы',
      first_order_only: true,
      min_order: null,
      min_order_minor: null,
      categories_note: 'Облачные серверы и Kubernetes',
      app_only: false,
      expires_at: '2027-03-31T23:59:59Z',
      source_kind: 'site',
      source_url: 'https://selectel.ru/blog/promo',
      self_checked: 'yes',
      not_personal: true,
      is_personal_suspected: false,
      personal_flag_reason: null,
      rejection_reason: null,
      promo_code_id: null,
      moderated_at: null,
      created_at: '2026-12-13T18:20:00Z',
    },
  ]

  return {
    merchants,
    merchantMeta,
    promoCodes,
    offers,
    submissions,
    farmChecks: new Map<string, StoredMockFarmCheck>(),
    farmCapabilities: adminVerificationCapabilitiesFixture(),
    farmCheckTiming: {
      queuedPollsBeforeRunning: 1,
      runningPollsBeforeTerminal: 1,
    },
    farmStartError: null,
    farmPollError: null,
    nextSeq: 200,
  }
}

let state: MockAdminState = createInitialState()

export function resetAdminMocks(): void {
  state = createInitialState()
}

export function setAdminFarmCapabilitiesMock(next: AdminVerificationCapabilitiesDto): void {
  state.farmCapabilities = next
}

export function setAdminFarmCheckMockTiming(next: Partial<MockFarmCheckTiming>): void {
  state.farmCheckTiming = {
    ...state.farmCheckTiming,
    ...next,
  }
}

export function setAdminFarmStartErrorMock(next: MockFarmErrorOverride | null): void {
  state.farmStartError = next
}

export function setAdminFarmPollErrorMock(next: MockFarmErrorOverride | null): void {
  state.farmPollError = next
}

export function adminMerchantFixtures(): AdminMerchantDto[] {
  return createInitialState().merchants
}

export function adminPromoCodeFixtures(merchantId?: string): V1PromoCode[] {
  const promos = createInitialState().promoCodes
  return merchantId ? promos.filter((p) => p.merchant_id === merchantId) : promos
}

export function adminSubmissionFixtures(): AdminSubmissionDto[] {
  return createInitialState().submissions
}

export function adminOfferFixtures(): AdminOfferDto[] {
  return createInitialState().offers.map((entry) => entry.dto)
}

export function adminVerificationCapabilitiesFixture(): AdminVerificationCapabilitiesDto {
  return {
    enabled: true,
    merchants: [
      {
        merchant_slug: 'yandex-lavka',
        display_name: 'Яндекс Лавка',
        platforms: ['web', 'mobile_web'],
        customer_types: ['all', 'new', 'existing'],
        regions: ['RU-MOW', 'RU-SPE'],
        available: true,
        circuit_state: 'closed',
        healthy_sessions: 3,
        online_slots: 2,
      },
      {
        merchant_slug: 'kuper',
        display_name: 'Купер',
        platforms: ['web', 'mobile_web'],
        customer_types: ['all', 'new', 'existing'],
        regions: ['RU-MOW'],
        available: true,
        circuit_state: 'closed',
        healthy_sessions: 2,
        online_slots: 2,
      },
      {
        merchant_slug: 'samokat',
        display_name: 'Самокат',
        platforms: ['web', 'mobile_web', 'app'],
        customer_types: ['all', 'new', 'existing'],
        regions: ['RU-MOW', 'RU-SPE'],
        available: true,
        circuit_state: 'closed',
        healthy_sessions: 2,
        online_slots: 2,
      },
      {
        merchant_slug: 'wildberries',
        display_name: 'Wildberries',
        platforms: ['web', 'mobile_web'],
        customer_types: ['all', 'new'],
        regions: ['RU-MOW'],
        available: false,
        circuit_state: 'open',
        healthy_sessions: 0,
        online_slots: 0,
      },
    ],
  }
}

export function adminFarmCheckFixtures(): Record<
  'queued' | 'running' | 'applied' | 'rejected' | 'inconclusive' | 'cancelled',
  AdminFarmCheckDto
> {
  const base: Omit<AdminFarmCheckDto, 'id' | 'status'> = {
    offer_id: MOCK_ADMIN_OFFER_IDS.samokat300,
    merchant_slug: 'samokat',
    farm_job_id: 'farm-job-101',
    method: 'cart_test',
    cached: false,
    coalesced: false,
    platform: 'app',
    customer_type: 'new',
    region: 'RU-MOW',
    discount: null,
    reject_reason: null,
    raw_reason: null,
    inconclusive_reason: null,
    conditions_note: null,
    created_at: '2026-12-14T12:40:00Z',
    started_at: null,
    finished_at: null,
  }
  return {
    queued: {
      ...base,
      id: '44444444-4444-4444-8444-444444444101',
      status: 'queued',
    },
    running: {
      ...base,
      id: '44444444-4444-4444-8444-444444444102',
      status: 'running',
      started_at: '2026-12-14T12:40:02Z',
    },
    applied: {
      ...base,
      id: '44444444-4444-4444-8444-444444444103',
      status: 'applied',
      discount: { minor: 30000, currency: 'RUB', percent: null },
      conditions_note: 'Скидка 300 ₽ применилась к эталонной корзине на ферме.',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:05Z',
    },
    rejected: {
      ...base,
      id: '44444444-4444-4444-8444-444444444104',
      offer_id: MOCK_ADMIN_OFFER_IDS.fresh15,
      status: 'rejected',
      reject_reason: 'min_order',
      raw_reason: 'Минимальная сумма заказа для применения промокода — 2 000 ₽',
      conditions_note: 'Эталонная корзина ниже порога минимальной суммы.',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:05Z',
    },
    inconclusive: {
      ...base,
      id: '44444444-4444-4444-8444-444444444105',
      offer_id: MOCK_ADMIN_OFFER_IDS.freeship,
      status: 'inconclusive',
      inconclusive_reason: 'captcha',
      raw_reason: 'antibot challenge detected during checkout',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:05Z',
    },
    cancelled: {
      ...base,
      id: '44444444-4444-4444-8444-444444444106',
      status: 'inconclusive',
      inconclusive_reason: 'cancelled',
      finished_at: '2026-12-14T12:40:01Z',
    },
  }
}

function buildMockFarmDiscount(offer?: AdminOfferDto, promo?: V1PromoCode): AdminFarmCheckDiscountDto {
  if (offer) {
    if (offer.value.kind === 'percent' && offer.value.amount > 0) {
      return { percent: offer.value.amount, minor: null, currency: null }
    }
    if (offer.value.amount > 0) {
      return {
        minor: Math.round(offer.value.amount * 100),
        currency: offer.value.currency ?? 'RUB',
        percent: null,
      }
    }
  }
  if (promo) {
    const parsed = promo.benefit.value ? Number.parseFloat(promo.benefit.value) : 0
    if (promo.benefit.kind === 'percent' && Number.isFinite(parsed) && parsed > 0) {
      return { percent: parsed, minor: null, currency: null }
    }
    if (promo.benefit.kind === 'fixed' && Number.isFinite(parsed) && parsed > 0) {
      return {
        minor: Math.round(parsed * 100),
        currency: promo.benefit.currency ?? 'RUB',
        percent: null,
      }
    }
  }
  return { minor: 30000, currency: 'RUB', percent: null }
}

function checkAuth(request: Request, role: 'admin' | 'staff'): Response | null {
  const header = request.headers.get('authorization') ?? ''
  const match = /^Bearer\s+(.+)$/i.exec(header.trim())
  const token = match?.[1]?.trim() ?? ''
  if (!token) {
    return HttpResponse.json({ error: 'unauthorized' }, { status: 401, headers: { 'www-authenticate': 'Bearer' } })
  }
  if (token === DEMO_ADMIN_TOKEN || token.startsWith('demo-admin')) {
    return null
  }
  if (token === DEMO_EDITOR_TOKEN || token.startsWith('demo-editor')) {
    if (role === 'staff') return null
    return HttpResponse.json({ error: 'forbidden' }, { status: 403 })
  }
  return HttpResponse.json({ error: 'unauthorized' }, { status: 401, headers: { 'www-authenticate': 'Bearer' } })
}

function syncMerchantVerificationToOffers(merchant: AdminMerchantDto): void {
  for (const promo of state.promoCodes) {
    if (promo.merchant_id === merchant.id) {
      promo.verification_enabled = merchant.effective_verification_enabled
      if (promo.verification_enabled) {
        delete promo.verification_message
      } else {
        promo.verification_message = 'Проверка временно недоступна'
      }
    }
  }
  for (const entry of state.offers) {
    if (entry.dto.merchant_id === merchant.id) {
      entry.dto.verification_enabled = merchant.effective_verification_enabled
      if (entry.dto.verification_enabled) {
        delete entry.dto.verification_message
      } else {
        entry.dto.verification_message = 'Проверка временно недоступна'
      }
    }
  }
}

function buildCreatedOfferDto(params: {
  id: string
  merchant: AdminMerchantDto
  meta: MerchantPublicMeta
  offerType: AdminOfferType
  code: string | null
  categorySlug: string
  benefit: OfferBenefitInputDto
  conditions?: OfferConditionsInputDto | null
  validFrom?: string | null
  validUntil?: string | null
  sourceKind?: AdminOfferSourceKind | null
  sourceName?: string | null
  sourceUrl?: string | null
  targetUrl?: string | null
  title?: string | null
  descriptionShort?: string | null
  mechanicText?: string | null
  availableInRf?: AdminOfferDto['availability'] extends infer A ? (A extends { status: infer S } ? S : never) : never
  availabilityReason?: string | null
  clockStart?: AdminOfferDto['clock_start']
  afterEnd?: string | null
  gotchas?: string[]
  eligibility?: AdminOfferDto['eligibility']
  howToGet?: AdminOfferDto['how_to_get']
  adMarking?: AdminOfferDto['ad_marking']
}): AdminOfferDto {
  const applyUrl = params.targetUrl || params.merchant.site_url
  const source: AdminOfferDto['source'] = params.sourceKind
    ? {
        kind: params.sourceKind,
        name: params.sourceName ?? null,
        url: params.sourceUrl ?? null,
        seen_at: '2026-12-14T12:00:00Z',
      }
    : params.sourceUrl || params.sourceName
      ? {
          kind: 'user_submission',
          name: params.sourceName ?? null,
          url: params.sourceUrl ?? null,
          seen_at: '2026-12-14T12:00:00Z',
        }
      : null

  return {
    id: params.id,
    type: params.offerType,
    merchant_id: params.merchant.id,
    merchant: {
      id: params.merchant.id,
      slug: params.merchant.id,
      name: params.merchant.name,
      site_url: params.merchant.site_url,
      logo_url: params.meta.logoUrl,
    },
    title: params.title?.trim() ? params.title.trim() : defaultOfferTitle(params.offerType, params.benefit),
    description_short: params.descriptionShort ?? null,
    mechanic_text: params.mechanicText ?? null,
    code: params.code,
    category: categoryTitleForSlug(params.categorySlug),
    category_slug: params.categorySlug,
    value: benefitInputToOfferValue(params.benefit),
    conditions: conditionsInputToOfferConditions(params.conditions),
    availability: params.availableInRf
      ? { status: params.availableInRf, reason: params.availabilityReason ?? null }
      : { status: 'yes', reason: null },
    starts_at: params.validFrom ?? null,
    expires_at: params.validUntil ?? null,
    ended_at: null,
    clock_start: params.clockStart ?? null,
    after_end: params.afterEnd ?? null,
    gotchas: params.gotchas ?? [],
    eligibility: params.eligibility ?? null,
    how_to_get: params.howToGet ?? [],
    fail_reasons: [],
    audience:
      params.conditions?.audience && params.conditions.audience.length > 0
        ? params.conditions.audience
        : ['individual'],
    source,
    apply_url: applyUrl,
    target_url: applyUrl,
    ad_marking: params.adMarking ?? null,
    verification: {
      last_checked_at: null,
      method: null,
      score: null,
      success_7d: 0,
      fail_7d: 0,
      check_status: null,
      check_context: null,
    },
    verification_enabled: params.merchant.effective_verification_enabled,
    ...(params.merchant.effective_verification_enabled ? {} : { verification_message: 'Проверка временно недоступна' }),
    lifecycle: 'active',
    changed_note: null,
    history: [
      {
        id: nextUuid('4', state.nextSeq++),
        date: '2026-12-14T12:00:00Z',
        event_type: 'created',
        title: 'Оффер опубликован',
        description: null,
        state: 'current',
      },
    ],
  }
}

export const adminHandlers = [
  http.get('*/api/v1/merchants', ({ request }) => {
    const url = new URL(request.url)
    const limit = Math.min(100, Math.max(1, Number(url.searchParams.get('limit') ?? 20) || 20))
    const offset = Math.min(10_000, Math.max(0, Number(url.searchParams.get('offset') ?? 0) || 0))
    const category = (url.searchParams.get('category') ?? '').trim()
    const featuredParam = url.searchParams.get('featured')
    const search = (url.searchParams.get('search') ?? '').trim().toLowerCase()

    let visible = state.merchants.filter((m) => m.effective_visible)
    if (category) {
      visible = visible.filter((m) => {
        const slug = state.merchantMeta[m.id]?.categorySlug ?? 'other'
        return slug === category || slug.startsWith(`${category}/`)
      })
    }
    if (featuredParam === 'true' || featuredParam === 'false') {
      const want = featuredParam === 'true'
      visible = visible.filter((m) => Boolean(state.merchantMeta[m.id]?.featured) === want)
    }
    if (search) {
      visible = visible.filter(
        (m) => m.name.toLowerCase().includes(search) || m.site_url.toLowerCase().includes(search),
      )
    }

    const slice = visible.slice(offset, offset + limit).map((m) => {
      const meta = state.merchantMeta[m.id] ?? {
        categorySlug: 'other',
        logoUrl: null,
        featured: false,
        howToApply: [],
        faq: [],
      }
      return {
        id: m.id,
        slug: m.id,
        name: m.name,
        site_url: m.site_url,
        ...(m.description ? { description: m.description } : {}),
        logo_url: meta.logoUrl,
        category: categoryTitleForSlug(meta.categorySlug),
        category_slug: meta.categorySlug,
        offer_count: m.promo_code_count,
        featured: meta.featured,
        how_to_apply: meta.howToApply,
        faq: meta.faq,
        verification_enabled: m.effective_verification_enabled,
        ...(m.effective_verification_enabled ? {} : { verification_message: 'Проверка временно недоступна' }),
      }
    })

    return HttpResponse.json({
      items: slice,
      total: visible.length,
      limit,
      offset,
      has_more: offset + limit < visible.length,
    })
  }),

  http.get('*/api/v1/offers', ({ request }) => {
    const url = new URL(request.url)
    const limit = Math.min(100, Math.max(1, Number(url.searchParams.get('limit') ?? 20) || 20))
    const offset = Math.min(10_000, Math.max(0, Number(url.searchParams.get('offset') ?? 0) || 0))
    const merchantId = (url.searchParams.get('merchant_id') ?? '').trim()
    const kind = (url.searchParams.get('kind') ?? '').trim()
    const category = (url.searchParams.get('category') ?? '').trim()
    const includeEndedParam = url.searchParams.get('include_ended')
    const includeEnded = includeEndedParam !== 'false'
    const search = (url.searchParams.get('search') ?? '').trim().toLowerCase()

    const visibleMerchantIds = new Set(state.merchants.filter((m) => m.effective_visible).map((m) => m.id))
    let filtered = state.offers
      .filter((entry) => entry.publicationStatus === 'published' && visibleMerchantIds.has(entry.dto.merchant_id))
      .map((entry) => entry.dto)

    if (merchantId) {
      filtered = filtered.filter((o) => o.merchant_id === merchantId)
    }
    if (kind === 'code') {
      filtered = filtered.filter((o) => o.type === 'promo_code')
    } else if (kind === 'sale') {
      filtered = filtered.filter((o) => o.type === 'sale')
    } else if (kind === 'cashback') {
      filtered = filtered.filter((o) => o.type === 'cashback')
    } else if (kind === 'free') {
      filtered = filtered.filter((o) => isFreeOfferType(o.type) || o.category_slug.startsWith('free'))
    }
    if (category) {
      filtered = filtered.filter((o) => o.category_slug === category || o.category_slug.startsWith(`${category}/`))
    }
    if (!includeEnded) {
      filtered = filtered.filter((o) => o.lifecycle !== 'ended' && o.lifecycle !== 'expired')
    }
    if (search) {
      filtered = filtered.filter(
        (o) =>
          o.title.toLowerCase().includes(search) ||
          o.merchant.name.toLowerCase().includes(search) ||
          (o.code?.toLowerCase().includes(search) ?? false) ||
          (o.description_short?.toLowerCase().includes(search) ?? false),
      )
    }

    const slice = filtered.slice(offset, offset + limit)
    return HttpResponse.json({
      items: slice,
      total: filtered.length,
      limit,
      offset,
      has_more: offset + limit < filtered.length,
    })
  }),

  // Strict UUID matcher so /api/v1/offers/check-duplicate and /api/v1/offers/recent are never intercepted.
  http.get(/\/api\/v1\/offers\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i, ({ request }) => {
    const id = new URL(request.url).pathname.split('/').pop() ?? ''
    const entry = state.offers.find((o) => o.dto.id === id)
    if (!entry || entry.publicationStatus !== 'published') {
      return HttpResponse.json({ error: 'offer not found' }, { status: 404 })
    }
    const merchant = state.merchants.find((m) => m.id === entry.dto.merchant_id)
    if (!merchant || !merchant.effective_visible) {
      return HttpResponse.json({ error: 'offer not found' }, { status: 404 })
    }
    return HttpResponse.json(entry.dto)
  }),

  http.get('*/api/v1/admin/merchants', ({ request }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const url = new URL(request.url)
    const limit = Math.min(100, Math.max(1, Number(url.searchParams.get('limit') ?? 20) || 20))
    const offset = Math.min(10_000, Math.max(0, Number(url.searchParams.get('offset') ?? 0) || 0))
    const status = url.searchParams.get('status')
    const verificationParam = url.searchParams.get('verification_enabled')
    const search = (url.searchParams.get('search') ?? '').trim().toLowerCase()

    let filtered = state.merchants.slice()
    if (status === 'visible' || status === 'hidden' || status === 'archived') {
      filtered = filtered.filter((m) => m.visibility_status === status)
    }
    if (verificationParam === 'true' || verificationParam === 'false') {
      const want = verificationParam === 'true'
      filtered = filtered.filter((m) => m.verification_enabled === want)
    }
    if (search) {
      filtered = filtered.filter(
        (m) => m.name.toLowerCase().includes(search) || m.site_url.toLowerCase().includes(search),
      )
    }

    const slice = filtered.slice(offset, offset + limit)
    return HttpResponse.json({
      items: slice,
      limit,
      offset,
      has_more: offset + limit < filtered.length,
    })
  }),

  http.post('*/api/v1/admin/merchants', async ({ request }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const body = (await request.json()) as CreateMerchantRequestDto
    const name = body.name?.trim() ?? ''
    const siteUrl = body.site_url?.trim() ?? ''
    if (!name || !siteUrl) {
      return HttpResponse.json({ error: 'name and site_url are required' }, { status: 400 })
    }

    const id = nextUuid('1', state.nextSeq++)
    const visible = body.visible ?? true
    const verificationEnabled = body.verification_enabled ?? true
    const created: AdminMerchantDto = {
      id,
      ...(body.slug?.trim() ? { slug: body.slug.trim() } : {}),
      name,
      site_url: siteUrl,
      ...(body.description?.trim() ? { description: body.description.trim() } : {}),
      visibility_status: visible ? 'visible' : 'hidden',
      visible,
      effective_visible: visible,
      verification_enabled: verificationEnabled,
      effective_verification_enabled: verificationEnabled,
      ...(verificationEnabled ? {} : { verification_message: 'Проверка временно недоступна' }),
      promo_code_count: 0,
      promo_check_count: 0,
    }

    state.merchants.unshift(created)
    state.merchantMeta[id] = {
      categorySlug: body.category?.trim() || 'other',
      logoUrl: body.logo_url?.trim() || null,
      featured: body.featured ?? false,
      howToApply: body.how_to_apply ?? [],
      faq: body.faq ?? [],
    }

    return HttpResponse.json(created, { status: 201 })
  }),

  http.get('*/api/v1/admin/merchants/:id', ({ request, params }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const merchant = state.merchants.find((m) => m.id === String(params['id']))
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    return HttpResponse.json(merchant)
  }),

  http.put('*/api/v1/admin/merchants/:id/visibility', async ({ request, params }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const merchant = state.merchants.find((m) => m.id === String(params['id']))
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const body = (await request.json()) as { visible?: boolean }
    if (typeof body.visible !== 'boolean') {
      return HttpResponse.json({ error: 'visible must be boolean' }, { status: 400 })
    }

    merchant.visible = body.visible
    merchant.effective_visible = body.visible
    merchant.visibility_status = body.visible ? 'visible' : 'hidden'
    return HttpResponse.json(merchant)
  }),

  http.put('*/api/v1/admin/merchants/:id/verification', async ({ request, params }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const merchant = state.merchants.find((m) => m.id === String(params['id']))
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const body = (await request.json()) as { enabled?: boolean }
    if (typeof body.enabled !== 'boolean') {
      return HttpResponse.json({ error: 'enabled must be boolean' }, { status: 400 })
    }

    const hasGlobalBlock = merchant.id === MOCK_ADMIN_MERCHANT_IDS.wildberries
    merchant.verification_enabled = body.enabled
    merchant.effective_verification_enabled = body.enabled && !hasGlobalBlock
    if (merchant.effective_verification_enabled) {
      delete merchant.verification_message
    } else {
      merchant.verification_message = 'Проверка временно недоступна'
    }

    syncMerchantVerificationToOffers(merchant)

    return HttpResponse.json(merchant)
  }),

  http.post('*/api/v1/admin/merchants/:id/archive', ({ request, params }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const merchant = state.merchants.find((m) => m.id === String(params['id']))
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })

    if (merchant.visibility_status !== 'archived') {
      merchant.visibility_status = 'archived'
      merchant.visible = false
      merchant.effective_visible = false
      merchant.verification_enabled = false
      merchant.effective_verification_enabled = false
      merchant.verification_message = 'Проверка временно недоступна'
      merchant.archived_at = '2026-12-13T12:00:00Z'
      syncMerchantVerificationToOffers(merchant)
    }
    return HttpResponse.json(merchant)
  }),

  http.patch('*/api/v1/merchants/:id', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const merchant = state.merchants.find((m) => m.id === String(params['id']))
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const patch = (await request.json()) as MerchantPatchDto
    if (patch.name !== undefined) merchant.name = patch.name.trim()
    if (patch.site_url !== undefined) merchant.site_url = patch.site_url.trim()
    if (patch.description !== undefined) {
      if (patch.description === null) delete merchant.description
      else merchant.description = patch.description
    }

    for (const entry of state.offers) {
      if (entry.dto.merchant_id === merchant.id) {
        entry.dto.merchant.name = merchant.name
        entry.dto.merchant.site_url = merchant.site_url
      }
    }
    return new HttpResponse(null, { status: 204 })
  }),

  http.get('*/api/v1/promocodes', ({ request }) => {
    const url = new URL(request.url)
    const merchantId = url.searchParams.get('merchant_id')
    const limit = Math.min(100, Math.max(1, Number(url.searchParams.get('limit') ?? 20) || 20))
    const offset = Math.min(10_000, Math.max(0, Number(url.searchParams.get('offset') ?? 0) || 0))

    const visibleMerchantIds = new Set(state.merchants.filter((m) => m.effective_visible).map((m) => m.id))
    let items = state.promoCodes.filter((promo) => visibleMerchantIds.has(promo.merchant_id))
    if (merchantId) {
      items = items.filter((promo) => promo.merchant_id === merchantId)
    }

    const slice = items.slice(offset, offset + limit)
    return HttpResponse.json({
      items: slice,
      limit,
      offset,
      has_more: offset + limit < items.length,
    })
  }),

  http.patch('*/api/v1/promocodes/:id', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const promo = state.promoCodes.find((p) => p.id === String(params['id']))
    if (!promo) return HttpResponse.json({ error: 'promo code not found' }, { status: 404 })
    const merchant = state.merchants.find((m) => m.id === promo.merchant_id)
    if (merchant?.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const patch = (await request.json()) as PromoCodePatchDto
    if (patch.benefit !== undefined) promo.benefit = patch.benefit
    if (patch.conditions !== undefined) promo.conditions = patch.conditions
    if (patch.valid_from !== undefined) {
      if (patch.valid_from === null) delete promo.valid_from
      else promo.valid_from = patch.valid_from
    }
    if (patch.valid_until !== undefined) {
      if (patch.valid_until === null) delete promo.valid_until
      else promo.valid_until = patch.valid_until
    }
    if (patch.target_url !== undefined) {
      promo.apply_url = patch.target_url ?? merchant?.site_url ?? ''
    }
    return new HttpResponse(null, { status: 204 })
  }),

  http.delete('*/api/v1/promocodes/:id', ({ request, params }) => {
    const authError = checkAuth(request, 'admin')
    if (authError) return authError

    const promoId = String(params['id'])
    const index = state.promoCodes.findIndex((p) => p.id === promoId)
    if (index === -1) return HttpResponse.json({ error: 'promo code not found' }, { status: 404 })
    const [removed] = state.promoCodes.splice(index, 1)
    const offerIndex = state.offers.findIndex((o) => o.dto.id === promoId)
    if (offerIndex !== -1) state.offers.splice(offerIndex, 1)
    if (removed) {
      const merchant = state.merchants.find((m) => m.id === removed.merchant_id)
      if (merchant && merchant.promo_code_count > 0) {
        merchant.promo_code_count -= 1
      }
    }
    return new HttpResponse(null, { status: 204 })
  }),

  http.get('*/api/v1/admin/submissions', ({ request }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const url = new URL(request.url)
    const limit = Math.min(100, Math.max(1, Number(url.searchParams.get('limit') ?? 20) || 20))
    const offset = Math.min(10_000, Math.max(0, Number(url.searchParams.get('offset') ?? 0) || 0))
    const status = url.searchParams.get('status')
    const merchantId = url.searchParams.get('merchant_id')
    const personalParam = url.searchParams.get('personal_suspected')
    const search = (url.searchParams.get('search') ?? '').trim().toLowerCase()

    let filtered = state.submissions.slice()
    if (status === 'pending' || status === 'published' || status === 'rejected') {
      filtered = filtered.filter((s) => s.status === status)
    }
    if (merchantId) {
      filtered = filtered.filter((s) => s.merchant_id === merchantId)
    }
    if (personalParam === 'true' || personalParam === 'false') {
      const want = personalParam === 'true'
      filtered = filtered.filter((s) => s.is_personal_suspected === want)
    }
    if (search) {
      filtered = filtered.filter(
        (s) =>
          s.code.toLowerCase().includes(search) ||
          s.value.toLowerCase().includes(search) ||
          s.submitted_merchant_name.toLowerCase().includes(search) ||
          (s.merchant_name?.toLowerCase().includes(search) ?? false),
      )
    }

    const slice = filtered.slice(offset, offset + limit)
    return HttpResponse.json({
      items: slice,
      total: filtered.length,
      limit,
      offset,
      has_more: offset + limit < filtered.length,
    })
  }),

  http.get('*/api/v1/admin/submissions/:id', ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const submission = state.submissions.find((s) => s.id === String(params['id']))
    if (!submission) return HttpResponse.json({ error: 'submission not found' }, { status: 404 })
    return HttpResponse.json(submission)
  }),

  http.post('*/api/v1/admin/submissions/:id/publish', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const submission = state.submissions.find((s) => s.id === String(params['id']))
    if (!submission) return HttpResponse.json({ error: 'submission not found' }, { status: 404 })
    if (submission.status !== 'pending') {
      return HttpResponse.json({ error: 'submission has already been moderated' }, { status: 409 })
    }

    const body = (await request.json()) as PublishSubmissionRequestDto
    if (body.is_personal || body.is_one_time) {
      return HttpResponse.json({ error: 'personal and one-time codes cannot be published' }, { status: 400 })
    }

    const targetMerchantId = body.merchant_id ?? submission.merchant_id
    if (!targetMerchantId) {
      return HttpResponse.json({ error: 'merchant_id is required' }, { status: 400 })
    }

    const merchant = state.merchants.find((m) => m.id === targetMerchantId)
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const offerType: AdminOfferType = body.offer_type ?? 'promo_code'
    const code = body.code !== undefined ? (body.code ? body.code.trim().toUpperCase() : null) : submission.code
    if (offerType === 'promo_code' && !code) {
      return HttpResponse.json({ error: 'code is required when offer_type is promo_code' }, { status: 400 })
    }

    const offerId = nextUuid('2', state.nextSeq++)
    const meta = state.merchantMeta[merchant.id] ?? {
      categorySlug: body.category.trim(),
      logoUrl: null,
      featured: false,
      howToApply: [],
      faq: [],
    }

    const offer = buildCreatedOfferDto({
      id: offerId,
      merchant,
      meta,
      offerType,
      code,
      categorySlug: body.category.trim(),
      benefit: body.benefit,
      conditions: body.conditions,
      validFrom: body.valid_from ?? null,
      validUntil: body.valid_until !== undefined ? body.valid_until : submission.expires_at,
      sourceKind: 'user_submission',
      sourceName: body.source_name ?? submission.submitted_merchant_name,
      sourceUrl: body.source_url !== undefined ? body.source_url : submission.source_url,
      targetUrl: body.target_url ?? null,
      title: body.title ?? null,
      descriptionShort: body.description_short ?? null,
      mechanicText: body.mechanic_text ?? null,
      availableInRf: body.available_in_rf ?? undefined,
      availabilityReason: body.availability_reason ?? null,
      clockStart: body.clock_start ?? null,
      afterEnd: body.after_end ?? null,
      gotchas: body.gotchas,
      eligibility: body.eligibility
        ? {
            ...body.eligibility,
            requirements_note: body.eligibility.requirements_note ?? null,
          }
        : null,
      howToGet: body.how_to_get?.map((step) => ({
        title: step.title,
        description: step.description ?? null,
      })),
      adMarking: body.ad_marking ?? null,
    })

    state.offers.unshift({ dto: offer, publicationStatus: 'published' })
    merchant.promo_code_count += 1

    if (
      offerType === 'promo_code' &&
      code &&
      (body.benefit.kind === 'percent' || body.benefit.kind === 'fixed' || body.benefit.kind === 'free_shipping')
    ) {
      state.promoCodes.unshift({
        id: offerId,
        merchant_id: merchant.id,
        code,
        category: body.category.trim(),
        benefit: benefitInputToV1Benefit(body.benefit),
        conditions: {
          customer_type: offer.conditions.customer_type,
          platform: offer.conditions.platform,
          ...(offer.conditions.min_order_minor !== null && offer.conditions.min_order_currency !== null
            ? {
                min_order_minor: offer.conditions.min_order_minor,
                min_order_currency: offer.conditions.min_order_currency,
              }
            : {}),
          ...(offer.conditions.categories_include.length > 0
            ? { include_products: offer.conditions.categories_include }
            : {}),
          ...(offer.conditions.categories_exclude.length > 0
            ? { exclude_products: offer.conditions.categories_exclude }
            : {}),
        },
        ...(offer.starts_at ? { valid_from: offer.starts_at } : {}),
        ...(offer.expires_at ? { valid_until: offer.expires_at } : {}),
        apply_url: offer.apply_url,
        ...(offer.source?.url ? { source_url: offer.source.url } : {}),
        verification_enabled: merchant.effective_verification_enabled,
        ...(merchant.effective_verification_enabled ? {} : { verification_message: 'Проверка временно недоступна' }),
      })
    }

    submission.status = 'published'
    submission.merchant_id = merchant.id
    submission.merchant_slug = merchant.id
    submission.merchant_name = merchant.name
    submission.promo_code_id = offerId
    submission.moderated_at = '2026-12-14T12:05:00Z'

    return HttpResponse.json({ submission, offer })
  }),

  http.post('*/api/v1/admin/submissions/:id/reject', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const submission = state.submissions.find((s) => s.id === String(params['id']))
    if (!submission) return HttpResponse.json({ error: 'submission not found' }, { status: 404 })
    if (submission.status !== 'pending') {
      return HttpResponse.json({ error: 'submission has already been moderated' }, { status: 409 })
    }

    const body = (await request.json()) as RejectSubmissionRequestDto
    const reason = body.reason?.trim() ?? ''
    if (!reason) {
      return HttpResponse.json({ error: 'reason must not be empty' }, { status: 400 })
    }

    submission.status = 'rejected'
    submission.rejection_reason = reason
    submission.moderated_at = '2026-12-14T12:10:00Z'
    return HttpResponse.json(submission)
  }),

  http.post('*/api/v1/admin/offers', async ({ request }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const body = (await request.json()) as CreateOfferRequestDto
    const merchant = state.merchants.find((m) => m.id === body.merchant_id)
    if (!merchant) return HttpResponse.json({ error: 'merchant not found' }, { status: 404 })
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const pubStatus: AdminOfferPublicationStatus = body.publication_status ?? 'published'
    if (pubStatus === 'published' && (body.is_personal || body.is_one_time)) {
      return HttpResponse.json({ error: 'personal and one-time codes cannot be published' }, { status: 400 })
    }

    const offerType: AdminOfferType = body.offer_type ?? 'promo_code'
    const code = body.code ? body.code.trim().toUpperCase() : null
    if (offerType === 'promo_code' && !code) {
      return HttpResponse.json({ error: 'code is required when offer_type is promo_code' }, { status: 400 })
    }

    const offerId = nextUuid('2', state.nextSeq++)
    const meta = state.merchantMeta[merchant.id] ?? {
      categorySlug: body.category.trim(),
      logoUrl: null,
      featured: false,
      howToApply: [],
      faq: [],
    }

    const offer = buildCreatedOfferDto({
      id: offerId,
      merchant,
      meta,
      offerType,
      code,
      categorySlug: body.category.trim(),
      benefit: body.benefit,
      conditions: body.conditions,
      validFrom: body.valid_from ?? null,
      validUntil: body.valid_until ?? null,
      sourceKind: body.source_kind ?? null,
      sourceName: body.source_name ?? null,
      sourceUrl: body.source_url ?? null,
      targetUrl: body.target_url ?? null,
      title: body.title ?? null,
      descriptionShort: body.description_short ?? null,
      mechanicText: body.mechanic_text ?? null,
      availableInRf: body.available_in_rf ?? undefined,
      availabilityReason: body.availability_reason ?? null,
      clockStart: body.clock_start ?? null,
      afterEnd: body.after_end ?? null,
      gotchas: body.gotchas,
      eligibility: body.eligibility
        ? {
            ...body.eligibility,
            requirements_note: body.eligibility.requirements_note ?? null,
          }
        : null,
      howToGet: body.how_to_get?.map((step) => ({
        title: step.title,
        description: step.description ?? null,
      })),
      adMarking: body.ad_marking ?? null,
    })

    state.offers.unshift({
      dto: offer,
      publicationStatus: pubStatus,
      isPersonal: Boolean(body.is_personal),
      isOneTime: Boolean(body.is_one_time),
    })
    if (pubStatus === 'published') {
      merchant.promo_code_count += 1
      if (
        offerType === 'promo_code' &&
        code &&
        (body.benefit.kind === 'percent' || body.benefit.kind === 'fixed' || body.benefit.kind === 'free_shipping')
      ) {
        state.promoCodes.unshift({
          id: offerId,
          merchant_id: merchant.id,
          code,
          category: body.category.trim(),
          benefit: benefitInputToV1Benefit(body.benefit),
          conditions: {
            customer_type: offer.conditions.customer_type,
            platform: offer.conditions.platform,
            ...(offer.conditions.min_order_minor !== null && offer.conditions.min_order_currency !== null
              ? {
                  min_order_minor: offer.conditions.min_order_minor,
                  min_order_currency: offer.conditions.min_order_currency,
                }
              : {}),
            ...(offer.conditions.categories_include.length > 0
              ? { include_products: offer.conditions.categories_include }
              : {}),
            ...(offer.conditions.categories_exclude.length > 0
              ? { exclude_products: offer.conditions.categories_exclude }
              : {}),
          },
          ...(offer.starts_at ? { valid_from: offer.starts_at } : {}),
          ...(offer.expires_at ? { valid_until: offer.expires_at } : {}),
          apply_url: offer.apply_url,
          ...(offer.source?.url ? { source_url: offer.source.url } : {}),
          verification_enabled: merchant.effective_verification_enabled,
          ...(merchant.effective_verification_enabled ? {} : { verification_message: 'Проверка временно недоступна' }),
        })
      }
    }

    return HttpResponse.json(offer, { status: 201 })
  }),

  http.post('*/api/v1/admin/offers/:id/checks/manual', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const offerId = String(params['id'])
    const offerEntry = state.offers.find((o) => o.dto.id === offerId)
    const promo = state.promoCodes.find((p) => p.id === offerId)
    if (!offerEntry && !promo) {
      return HttpResponse.json({ error: 'offer not found' }, { status: 404 })
    }

    const merchantId = offerEntry?.dto.merchant_id ?? promo!.merchant_id
    const merchant = state.merchants.find((m) => m.id === merchantId)
    if (merchant?.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }

    const body = (await request.json()) as ManualCheckRequestDto
    if (body.status !== 'applied' && body.status !== 'rejected' && body.status !== 'inconclusive') {
      return HttpResponse.json({ error: 'status must be applied, rejected, or inconclusive' }, { status: 400 })
    }

    const checkedAt = body.checked_at ?? '2026-12-14T12:30:00Z'
    const customerType = body.customer_type ?? 'unknown'
    const platform = body.platform ?? 'unknown'

    if (promo) {
      promo.latest_check = {
        method: 'manual',
        status: body.status,
        finished_at: checkedAt,
        context: { customer_type: customerType, platform },
      }
    }

    if (offerEntry) {
      const ver = offerEntry.dto.verification
      ver.last_checked_at = checkedAt
      ver.method = 'manual'
      ver.check_status = body.status
      ver.check_context = { customer_type: customerType, platform }
      if (body.status === 'applied') {
        ver.success_7d += 1
        ver.score = Math.min(99, Math.max(ver.score ?? 85, 88))
      } else if (body.status === 'rejected') {
        ver.fail_7d += 1
        ver.score = Math.max(10, (ver.score ?? 50) - 25)
      }
    }

    if (merchant) {
      merchant.promo_check_count += 1
    }

    const response: ManualCheckResponseDto = {
      id: nextUuid('4', state.nextSeq++),
      offer_id: offerId,
      method: 'manual',
      status: body.status,
      checked_at: checkedAt,
      context: { customer_type: customerType, platform },
      discount: body.discount ?? null,
      min_order_minor: body.min_order_minor ?? null,
      min_order_currency: body.min_order_currency ?? null,
      conditions_note: body.conditions_note ?? null,
      reason_code: body.reason_code ?? null,
      note: body.note ?? null,
    }

    return HttpResponse.json(response, { status: 201 })
  }),

  http.get('*/api/v1/admin/verification/capabilities', ({ request }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError
    return HttpResponse.json(state.farmCapabilities)
  }),

  http.post('*/api/v1/admin/offers/:id/checks/farm', async ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    if (state.farmStartError) {
      return HttpResponse.json({ error: state.farmStartError.error }, { status: state.farmStartError.status })
    }

    const offerId = String(params['id'])
    const offerEntry = state.offers.find((o) => o.dto.id === offerId)
    const promo = state.promoCodes.find((p) => p.id === offerId)
    if (!offerEntry && !promo) {
      return HttpResponse.json({ error: 'not found' }, { status: 404 })
    }

    if (offerEntry && (offerEntry.dto.type !== 'promo_code' || !offerEntry.dto.code?.trim())) {
      return HttpResponse.json(
        { error: 'only promo_code offers with a non-empty code can be verified' },
        { status: 400 },
      )
    }

    if (offerEntry?.isPersonal || offerEntry?.isOneTime) {
      return HttpResponse.json(
        { error: 'personal or one-time promo codes cannot be verified automatically' },
        { status: 409 },
      )
    }

    const merchantId = offerEntry?.dto.merchant_id ?? promo!.merchant_id
    const merchant = state.merchants.find((m) => m.id === merchantId)
    if (!merchant) {
      return HttpResponse.json({ error: 'not found' }, { status: 404 })
    }
    if (merchant.visibility_status === 'archived') {
      return HttpResponse.json({ error: 'merchant is archived' }, { status: 409 })
    }
    if (!merchant.effective_verification_enabled) {
      return HttpResponse.json({ error: 'Проверка временно недоступна' }, { status: 503 })
    }
    const merchantSlug = merchant.slug?.trim()
    if (!merchantSlug) {
      return HttpResponse.json({ error: 'merchant is not configured for farm verification' }, { status: 422 })
    }

    const capabilities = state.farmCapabilities
    if (!capabilities.enabled) {
      return HttpResponse.json({ error: 'checker farm is disabled' }, { status: 503 })
    }
    const matchedCap = capabilities.merchants.find((m) => m.merchant_slug === merchantSlug)
    if (!matchedCap || !isFarmCapabilityReady(toAdminFarmCapabilityMerchant(matchedCap))) {
      return HttpResponse.json({ error: 'checker farm adapter is unavailable' }, { status: 503 })
    }

    let body: StartAdminFarmCheckRequestDto = {}
    try {
      const text = await request.text()
      if (text.trim() !== '') {
        body = JSON.parse(text) as StartAdminFarmCheckRequestDto
      }
    } catch {
      return HttpResponse.json({ error: 'invalid input' }, { status: 400 })
    }

    if (
      body.platform !== undefined &&
      body.platform !== 'web' &&
      body.platform !== 'mobile_web' &&
      body.platform !== 'app'
    ) {
      return HttpResponse.json({ error: 'platform must be web, mobile_web, or app' }, { status: 400 })
    }
    if (
      body.customer_type !== undefined &&
      body.customer_type !== 'all' &&
      body.customer_type !== 'new' &&
      body.customer_type !== 'existing'
    ) {
      return HttpResponse.json({ error: 'customer_type must be all, new, or existing' }, { status: 400 })
    }
    if (body.region !== undefined) {
      const trimmedRegion = body.region.trim()
      if (trimmedRegion !== '' && (Array.from(trimmedRegion).length > 32 || /[\s\p{Cc}]/u.test(trimmedRegion))) {
        return HttpResponse.json({ error: 'region must be at most 32 non-whitespace characters' }, { status: 400 })
      }
    }

    const offerPlatform = offerEntry?.dto.conditions.platform ?? promo?.conditions.platform ?? 'web'
    const platform: FarmPlatform = body.platform ?? (offerPlatform === 'app' ? 'app' : 'web')
    const offerCustomerType = offerEntry?.dto.conditions.customer_type ?? promo?.conditions.customer_type ?? 'all'
    const customerType: FarmCustomerType =
      body.customer_type ??
      (offerCustomerType === 'new' || offerCustomerType === 'existing' ? offerCustomerType : 'all')
    const region = body.region?.trim() || 'RU-MOW'
    const forceRefresh = body.force_refresh === true

    const existingEntries = Array.from(state.farmChecks.values())
    const activeMatch = existingEntries.find(
      (entry) =>
        entry.dto.offer_id === offerId &&
        entry.dto.platform === platform &&
        entry.dto.customer_type === customerType &&
        entry.dto.region === region &&
        (entry.dto.status === 'queued' || entry.dto.status === 'running'),
    )
    if (activeMatch) {
      return HttpResponse.json({ ...activeMatch.dto, cached: false, coalesced: true }, { status: 200 })
    }

    if (!forceRefresh) {
      const cachedMatch = existingEntries
        .toReversed()
        .find(
          (entry) =>
            entry.dto.offer_id === offerId &&
            entry.dto.platform === platform &&
            entry.dto.customer_type === customerType &&
            entry.dto.region === region &&
            (entry.dto.status === 'applied' || entry.dto.status === 'rejected'),
        )
      if (cachedMatch) {
        return HttpResponse.json({ ...cachedMatch.dto, cached: true, coalesced: false }, { status: 200 })
      }
    }

    const seq = state.nextSeq++
    const checkId = nextUuid('4', seq)
    const created: AdminFarmCheckDto = {
      id: checkId,
      offer_id: offerId,
      merchant_slug: merchantSlug,
      farm_job_id: `farm-job-${seq}`,
      method: 'cart_test',
      status: 'queued',
      cached: false,
      coalesced: false,
      platform,
      customer_type: customerType,
      region,
      discount: null,
      reject_reason: null,
      raw_reason: null,
      inconclusive_reason: null,
      conditions_note: null,
      created_at: '2026-12-14T12:40:00Z',
      started_at: null,
      finished_at: null,
    }
    state.farmChecks.set(checkId, { dto: created, pollCount: 0 })
    return HttpResponse.json(created, { status: 202 })
  }),

  http.get('*/api/v1/admin/checks/:id', ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    if (state.farmPollError) {
      return HttpResponse.json({ error: state.farmPollError.error }, { status: state.farmPollError.status })
    }

    const checkId = String(params['id'])
    const stored = state.farmChecks.get(checkId)
    if (!stored) {
      return HttpResponse.json({ error: 'not found' }, { status: 404 })
    }

    const url = new URL(request.url)
    const shouldRefresh = url.searchParams.get('refresh') === 'true'
    if (!shouldRefresh) {
      return HttpResponse.json(stored.dto)
    }

    if (stored.dto.status === 'queued') {
      stored.pollCount += 1
      if (stored.pollCount >= state.farmCheckTiming.queuedPollsBeforeRunning) {
        stored.pollCount = 0
        stored.dto = {
          ...stored.dto,
          status: 'running',
          started_at: '2026-12-14T12:40:02Z',
        }
      }
    } else if (stored.dto.status === 'running') {
      stored.pollCount += 1
      if (stored.pollCount >= state.farmCheckTiming.runningPollsBeforeTerminal) {
        const offerEntry = state.offers.find((o) => o.dto.id === stored.dto.offer_id)
        const promo = state.promoCodes.find((p) => p.id === stored.dto.offer_id)
        const merchant = state.merchants.find((m) => m.id === (offerEntry?.dto.merchant_id ?? promo?.merchant_id))
        const codeUpper = (offerEntry?.dto.code ?? promo?.code ?? '').trim().toUpperCase()
        const finishedAt = '2026-12-14T12:40:05Z'

        if (codeUpper === 'FRESH15' || codeUpper.includes('REJECT')) {
          const isFresh15 = codeUpper === 'FRESH15'
          stored.dto = {
            ...stored.dto,
            status: 'rejected',
            reject_reason: isFresh15 ? 'min_order' : 'expired',
            raw_reason: isFresh15
              ? 'Минимальная сумма заказа для применения промокода — 2 000 ₽'
              : 'Промокод не найден или срок его действия истёк',
            conditions_note: isFresh15 ? 'Эталонная корзина ниже порога минимальной суммы.' : null,
            finished_at: finishedAt,
          }

          if (offerEntry) {
            const ver = offerEntry.dto.verification
            ver.last_checked_at = finishedAt
            ver.method = 'cart_test'
            ver.check_status = 'rejected'
            ver.check_context = {
              customer_type: stored.dto.customer_type,
              platform: stored.dto.platform === 'app' ? 'app' : 'web',
            }
            ver.fail_7d += 1
            ver.score = isFresh15 ? 35 : Math.max(15, (ver.score ?? 60) - 35)
            offerEntry.dto.history.unshift({
              id: nextUuid('4', state.nextSeq++),
              date: finishedAt,
              event_type: 'verified',
              title: 'Проверка на ферме: отклонён',
              description: stored.dto.raw_reason ?? null,
              state: 'current',
            })
          }
        } else if (codeUpper === 'FREESHIP' || codeUpper.includes('INCONCL') || codeUpper.includes('CAPTCHA')) {
          stored.dto = {
            ...stored.dto,
            status: 'inconclusive',
            inconclusive_reason: 'captcha',
            raw_reason: 'antibot challenge detected during checkout',
            conditions_note: null,
            finished_at: finishedAt,
          }
          // Per BR-823: technical inconclusive results must NOT overwrite previous decisive verification or score.
        } else {
          const discount = buildMockFarmDiscount(offerEntry?.dto, promo)
          stored.dto = {
            ...stored.dto,
            status: 'applied',
            discount,
            conditions_note:
              codeUpper === 'SAMOKAT300'
                ? 'Скидка 300 ₽ применилась к эталонной корзине на ферме.'
                : 'Промокод успешно применился к эталонной корзине на ферме.',
            finished_at: finishedAt,
          }

          if (offerEntry) {
            const ver = offerEntry.dto.verification
            ver.last_checked_at = finishedAt
            ver.method = 'cart_test'
            ver.check_status = 'applied'
            ver.check_context = {
              customer_type: stored.dto.customer_type,
              platform: stored.dto.platform === 'app' ? 'app' : 'web',
            }
            ver.success_7d += 1
            ver.score = ver.score === null ? 91 : Math.min(99, ver.score + 3)
            offerEntry.dto.history.unshift({
              id: nextUuid('4', state.nextSeq++),
              date: finishedAt,
              event_type: 'verified',
              title: 'Проверка на ферме: применился',
              description: stored.dto.conditions_note ?? null,
              state: 'current',
            })
          }
        }

        if (merchant) {
          merchant.promo_check_count += 1
        }
      }
    }

    return HttpResponse.json(stored.dto)
  }),

  http.post('*/api/v1/admin/checks/:id/cancel', ({ request, params }) => {
    const authError = checkAuth(request, 'staff')
    if (authError) return authError

    const checkId = String(params['id'])
    const stored = state.farmChecks.get(checkId)
    if (!stored) {
      return HttpResponse.json({ error: 'not found' }, { status: 404 })
    }
    if (stored.dto.status !== 'queued') {
      return HttpResponse.json({ error: 'check cannot be cancelled in its current state' }, { status: 409 })
    }

    stored.dto = {
      ...stored.dto,
      status: 'inconclusive',
      inconclusive_reason: 'cancelled',
      finished_at: '2026-12-14T12:40:01Z',
    }
    const offerEntry = state.offers.find((o) => o.dto.id === stored.dto.offer_id)
    const promo = state.promoCodes.find((p) => p.id === stored.dto.offer_id)
    const merchant = state.merchants.find((m) => m.id === (offerEntry?.dto.merchant_id ?? promo?.merchant_id))
    if (merchant) {
      merchant.promo_check_count += 1
    }
    return HttpResponse.json(stored.dto)
  }),

  // Bridge «Открыть на витрине» (/m/<uuid>) in legacy mock / static-demo mode for admin UUIDs
  // without touching slug-based public fixtures.
  http.get(/\/api\/merchants\/(11111111-1111-4111-8111-[0-9a-f]{12})$/i, ({ request }) => {
    const id = new URL(request.url).pathname.split('/').pop() ?? ''
    const merchant = state.merchants.find((m) => m.id === id)
    if (!merchant || !merchant.effective_visible) {
      return HttpResponse.json({ message: 'Not found' }, { status: 404 })
    }
    const meta = state.merchantMeta[merchant.id]
    return HttpResponse.json({
      slug: merchant.id,
      name: merchant.name,
      logo_url: meta?.logoUrl ?? null,
      site_url: merchant.site_url,
      description: merchant.description ?? null,
      category: categoryTitleForSlug(meta?.categorySlug ?? 'food'),
      category_slug: meta?.categorySlug ?? 'food',
      updated_at: '2026-12-01T10:00:00Z',
      how_to_apply:
        meta && meta.howToApply.length > 0
          ? meta.howToApply
          : [
              `Выберите подходящий промокод для ${merchant.name}`,
              'Скопируйте код и перейдите на сайт магазина',
              'Примените условия при оформлении заказа',
            ],
      faq: meta?.faq ?? [],
      last_working_code_at: null,
      verification_enabled: merchant.effective_verification_enabled,
      verification_message: merchant.verification_message ?? null,
    })
  }),

  http.get(/\/api\/merchants\/(11111111-1111-4111-8111-[0-9a-f]{12})\/offers$/i, ({ request }) => {
    const parts = new URL(request.url).pathname.split('/')
    const id = parts[parts.length - 2] ?? ''
    const merchant = state.merchants.find((m) => m.id === id)
    if (!merchant || !merchant.effective_visible) {
      return HttpResponse.json({ items: [], total: 0 })
    }
    const items = state.promoCodes
      .filter((p) => p.merchant_id === id)
      .map((promo) => {
        const numericValue = promo.benefit.value ? Number.parseFloat(promo.benefit.value) : 0
        const amount = Number.isFinite(numericValue) ? numericValue : 0
        return {
          id: promo.id,
          type: 'promo_code' as const,
          category_slug: promo.category || 'food',
          merchant: { slug: merchant.id, name: merchant.name, logo_url: null },
          title:
            promo.benefit.kind === 'percent'
              ? `Скидка ${amount}%`
              : promo.benefit.kind === 'fixed'
                ? `Скидка ${amount} ${promo.benefit.currency ?? 'RUB'}`
                : 'Бесплатная доставка',
          description_short: null,
          mechanic_text: promo.benefit.kind === 'free_shipping' ? 'Бесплатная доставка' : null,
          code: promo.code,
          value: {
            amount,
            currency: promo.benefit.kind === 'fixed' ? (promo.benefit.currency ?? 'RUB') : null,
            kind: promo.benefit.kind === 'percent' ? ('percent' as const) : ('fixed' as const),
            duration_days: null,
            label: promo.benefit.kind === 'free_shipping' ? 'Бесплатная доставка' : null,
          },
          conditions: {
            min_order: promo.conditions.min_order_minor != null ? promo.conditions.min_order_minor / 100 : null,
            min_order_currency: promo.conditions.min_order_currency ?? 'RUB',
            categories_include: promo.conditions.include_products ?? [],
            categories_exclude: promo.conditions.exclude_products ?? [],
            customer_type: promo.conditions.customer_type,
            stackable_with: null,
            platform: promo.conditions.platform,
            region_allow: [],
            region_deny: [],
            requirements: [],
          },
          availability: null,
          starts_at: promo.valid_from ?? null,
          expires_at: promo.valid_until ?? null,
          ended_at: null,
          after_end: null,
          gotchas: [],
          eligibility: null,
          how_to_get: [],
          fail_reasons: [],
          history: [],
          changed_note: null,
          audience: ['individual' as const],
          source: null,
          target_url: promo.apply_url || merchant.site_url,
          ad_marking: null,
          verification: {
            last_checked_at: promo.latest_check?.finished_at ?? null,
            method: promo.latest_check ? ('cart_test' as const) : null,
            score: promo.latest_check?.status === 'applied' ? 92 : null,
            success_7d: promo.latest_check?.status === 'applied' ? 1 : 0,
            fail_7d: 0,
            check_status: promo.latest_check?.status ?? null,
            check_context: promo.latest_check?.context ?? null,
            verification_enabled: merchant.effective_verification_enabled,
            verification_message: merchant.verification_message ?? null,
          },
          lifecycle: 'active' as const,
        }
      })
    return HttpResponse.json({ items, total: items.length })
  }),
]
