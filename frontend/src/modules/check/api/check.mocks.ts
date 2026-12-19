import { http, HttpResponse } from 'msw'

import { publicAssetUrl } from '@/common/http.ts'

import { PUBLIC_CHECK_CODE_PATTERN, PUBLIC_CHECK_DEFAULT_REGION } from '../model/check.ts'
import {
  createPublicCheckRequestDto,
  type PublicCheckMerchantDto,
  type PublicCheckMerchantsResponseDto,
  type PublicCheckResponseDto,
} from './check.dto.ts'

export const MOCK_CHECK_MERCHANT_IDS = {
  yandexLavka: '55555555-5555-4555-8555-555555555501',
  kuper: '55555555-5555-4555-8555-555555555502',
  yandexEda: '55555555-5555-4555-8555-555555555503',
} as const

export const MOCK_CATALOG_KUPER_OFFER_ID = '66666666-6666-4666-8666-666666666612'

const FIXED_BASE_TIME_MS = Date.parse('2026-12-19T12:00:00Z')

export function publicCheckMerchantsFixture(): PublicCheckMerchantsResponseDto {
  const items: PublicCheckMerchantDto[] = [
    {
      id: MOCK_CHECK_MERCHANT_IDS.yandexLavka,
      name: 'Яндекс Лавка',
      slug: 'yandex-lavka',
      site_url: 'https://lavka.yandex.ru/',
      logo_url: null,
      verification_enabled: true,
      available: true,
      platforms: ['web', 'mobile_web'],
      customer_types: ['all', 'new', 'existing'],
      regions: ['RU-MOW', 'RU-SPE'],
    },
    {
      id: MOCK_CHECK_MERCHANT_IDS.kuper,
      name: 'Купер',
      slug: 'kuper',
      site_url: 'https://kuper.ru/',
      logo_url: null,
      verification_enabled: true,
      available: true,
      platforms: ['web', 'mobile_web'],
      customer_types: ['all', 'new', 'existing'],
      regions: ['RU-MOW', 'RU-SPE'],
    },
    {
      id: MOCK_CHECK_MERCHANT_IDS.yandexEda,
      name: 'Яндекс Еда',
      slug: 'yandex-eda',
      site_url: 'https://eda.yandex.ru/',
      logo_url: publicAssetUrl('/brands/yandex-eda.svg'),
      verification_enabled: false,
      available: false,
      platforms: ['web'],
      customer_types: ['all'],
      regions: ['RU-MOW'],
    },
  ]

  return { enabled: true, items }
}

interface StoredMockCheck {
  dto: PublicCheckResponseDto
  pollCount: number
}

let mockSeq = 1
const mockChecks = new Map<string, StoredMockCheck>()

function nextCheckUuid(): string {
  const tail = String(mockSeq++).padStart(12, '0')
  return `77777777-7777-4777-8777-${tail}`
}

function isPersonalMockCode(code: string): boolean {
  return code === 'PERSONAL-1234-ABCD' || code.includes('PERSONAL') || code.includes('ONETIME')
}

function resolveTerminalOutcome(
  code: string,
  merchantSlug: string,
): Pick<
  PublicCheckResponseDto,
  | 'status'
  | 'discount'
  | 'reject_reason'
  | 'raw_reason'
  | 'inconclusive_reason'
  | 'conditions_note'
  | 'is_in_catalog'
  | 'offer_id'
> {
  if (code === 'EXPIRED2025') {
    return {
      status: 'rejected',
      discount: null,
      reject_reason: 'expired',
      raw_reason: 'Срок действия промокода истёк',
      inconclusive_reason: null,
      conditions_note: null,
      is_in_catalog: false,
      offer_id: null,
    }
  }
  if (code === 'MINORDER') {
    return {
      status: 'rejected',
      discount: null,
      reject_reason: 'min_order',
      raw_reason: 'Минимальная сумма заказа для применения промокода — 2 000 ₽',
      inconclusive_reason: null,
      conditions_note: null,
      is_in_catalog: false,
      offer_id: null,
    }
  }
  if (code === 'CAPTCHA') {
    return {
      status: 'inconclusive',
      discount: null,
      reject_reason: null,
      raw_reason: 'SmartCaptcha challenge detected on checkout',
      inconclusive_reason: 'captcha',
      conditions_note: null,
      is_in_catalog: false,
      offer_id: null,
    }
  }
  if (code === 'KUPER500' && merchantSlug === 'kuper') {
    return {
      status: 'applied',
      discount: { minor: 50000, currency: 'RUB', percent: null },
      reject_reason: null,
      raw_reason: null,
      inconclusive_reason: null,
      conditions_note: 'Скидка применилась к заказу из гипермаркетов от 2 500 ₽.',
      is_in_catalog: true,
      offer_id: MOCK_CATALOG_KUPER_OFFER_ID,
    }
  }
  if (code === 'PERCENT15') {
    return {
      status: 'applied',
      discount: { minor: null, currency: null, percent: 15 },
      reject_reason: null,
      raw_reason: null,
      inconclusive_reason: null,
      conditions_note: 'Скидка 15% применилась на базовую корзину.',
      is_in_catalog: false,
      offer_id: null,
    }
  }
  return {
    status: 'applied',
    discount: { minor: 30000, currency: 'RUB', percent: null },
    reject_reason: null,
    raw_reason: null,
    inconclusive_reason: null,
    conditions_note: 'Скидка применилась к тестовой корзине от 1 500 ₽.',
    is_in_catalog: false,
    offer_id: null,
  }
}

async function handleCreatePublicCheck(request: Request) {
  let body: unknown
  try {
    body = await request.json()
  } catch {
    return HttpResponse.json({ error: 'invalid JSON body' }, { status: 400 })
  }

  const parsed = createPublicCheckRequestDto.safeParse(body)
  if (!parsed.success) {
    return HttpResponse.json({ error: 'invalid request body' }, { status: 400 })
  }

  const code = parsed.data.code.trim().toUpperCase()
  if (!PUBLIC_CHECK_CODE_PATTERN.test(code)) {
    return HttpResponse.json(
      { error: 'code must be 2 to 64 ASCII letters, digits, hyphens, or underscores' },
      { status: 400 },
    )
  }

  if (isPersonalMockCode(code)) {
    return HttpResponse.json(
      { error: 'Персональные и одноразовые промокоды нельзя проверять автоматически' },
      { status: 409 },
    )
  }

  if (code === 'LIMIT429') {
    return HttpResponse.json(
      { error: 'rate limit exceeded', retry_after_seconds: 45 },
      { status: 429, headers: { 'retry-after': '45', 'cache-control': 'no-store' } },
    )
  }

  const fixture = publicCheckMerchantsFixture()
  const merchant = fixture.items.find((item) => item.id === parsed.data.merchant_id)
  if (!merchant) {
    return HttpResponse.json({ error: 'not found' }, { status: 404 })
  }
  if (!merchant.verification_enabled || !merchant.available) {
    return HttpResponse.json({ error: 'Проверка временно недоступна' }, { status: 503 })
  }

  const platform = parsed.data.platform ?? merchant.platforms[0] ?? 'web'
  if (merchant.platforms.length > 0 && !merchant.platforms.includes(platform)) {
    return HttpResponse.json({ error: 'merchant is not configured for farm verification' }, { status: 422 })
  }

  const customerType = parsed.data.customer_type ?? 'all'
  const region = parsed.data.region?.trim() || merchant.regions[0] || PUBLIC_CHECK_DEFAULT_REGION
  const createdAt = new Date(FIXED_BASE_TIME_MS + mockSeq * 1000).toISOString()

  if (code === 'CACHED300') {
    const cachedDto: PublicCheckResponseDto = {
      id: nextCheckUuid(),
      merchant_id: merchant.id,
      merchant_name: merchant.name,
      code,
      offer_id: null,
      is_in_catalog: false,
      status: 'applied',
      cached: true,
      coalesced: false,
      platform,
      customer_type: customerType,
      region,
      discount: { minor: 30000, currency: 'RUB', percent: null },
      reject_reason: null,
      raw_reason: null,
      inconclusive_reason: null,
      conditions_note: 'Скидка применилась к тестовой корзине от 1 500 ₽.',
      created_at: createdAt,
      started_at: createdAt,
      finished_at: createdAt,
    }
    mockChecks.set(cachedDto.id, { dto: cachedDto, pollCount: 2 })
    return HttpResponse.json(cachedDto, { status: 200, headers: { 'cache-control': 'no-store' } })
  }

  const queuedDto: PublicCheckResponseDto = {
    id: nextCheckUuid(),
    merchant_id: merchant.id,
    merchant_name: merchant.name,
    code,
    offer_id: code === 'KUPER500' && merchant.slug === 'kuper' ? MOCK_CATALOG_KUPER_OFFER_ID : null,
    is_in_catalog: code === 'KUPER500' && merchant.slug === 'kuper',
    status: 'queued',
    cached: false,
    coalesced: code === 'COALESCED',
    platform,
    customer_type: customerType,
    region,
    discount: null,
    reject_reason: null,
    raw_reason: null,
    inconclusive_reason: null,
    conditions_note: null,
    created_at: createdAt,
    started_at: null,
    finished_at: null,
  }
  mockChecks.set(queuedDto.id, { dto: queuedDto, pollCount: 0 })
  return HttpResponse.json(queuedDto, {
    status: queuedDto.coalesced ? 200 : 202,
    headers: { 'cache-control': 'no-store' },
  })
}

function handleGetPublicCheck(id: string) {
  const entry = mockChecks.get(id)
  if (!entry) {
    return HttpResponse.json({ error: 'not found' }, { status: 404, headers: { 'cache-control': 'no-store' } })
  }

  const baseMs = Date.parse(entry.dto.created_at)
  const merchant = publicCheckMerchantsFixture().items.find((item) => item.id === entry.dto.merchant_id)

  if (entry.dto.status === 'queued') {
    entry.pollCount += 1
    entry.dto = {
      ...entry.dto,
      status: 'running',
      cached: false,
      coalesced: false,
      started_at: new Date(baseMs + 2000).toISOString(),
    }
  } else if (entry.dto.status === 'running') {
    entry.pollCount += 1
    const outcome = resolveTerminalOutcome(entry.dto.code, merchant?.slug ?? '')
    entry.dto = {
      ...entry.dto,
      ...outcome,
      cached: false,
      coalesced: false,
      finished_at: new Date(baseMs + 5000).toISOString(),
    }
  }

  return HttpResponse.json(entry.dto, { status: 200, headers: { 'cache-control': 'no-store' } })
}

export function resetPublicCheckMocks(): void {
  mockSeq = 1
  mockChecks.clear()
}

export const checkHandlers = [
  http.get('*/api/v1/checks/merchants', () =>
    HttpResponse.json(publicCheckMerchantsFixture(), { status: 200, headers: { 'cache-control': 'no-store' } }),
  ),
  http.post('*/api/v1/checks', async ({ request }) => handleCreatePublicCheck(request)),
  http.get('*/api/v1/checks/:id', ({ params }) => handleGetPublicCheck(String(params['id']))),
]
