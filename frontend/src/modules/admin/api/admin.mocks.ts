import { http, HttpResponse } from 'msw'

import type { V1PromoCode } from '@/common/catalog-v1.ts'

import type { AdminMerchantDto, MerchantPatchDto, PromoCodePatchDto } from './admin.dto.ts'

export const DEMO_ADMIN_TOKEN = 'demo-admin-token'
export const DEMO_EDITOR_TOKEN = 'demo-editor-token'

export const MOCK_ADMIN_MERCHANT_IDS = {
  samokat: '11111111-1111-4111-8111-111111111101',
  yandexEda: '11111111-1111-4111-8111-111111111102',
  ozon: '11111111-1111-4111-8111-111111111103',
  wildberries: '11111111-1111-4111-8111-111111111104',
  archivedShop: '11111111-1111-4111-8111-111111111105',
} as const

interface MockAdminState {
  merchants: AdminMerchantDto[]
  promoCodes: V1PromoCode[]
}

function createInitialState(): MockAdminState {
  return {
    merchants: [
      {
        id: MOCK_ADMIN_MERCHANT_IDS.samokat,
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
    ],
    promoCodes: [
      {
        id: '22222222-2222-4222-8222-222222222201',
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
        id: '22222222-2222-4222-8222-222222222202',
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
        id: '22222222-2222-4222-8222-222222222203',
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
        id: '22222222-2222-4222-8222-222222222204',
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
        id: '22222222-2222-4222-8222-222222222205',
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
    ],
  }
}

let state: MockAdminState = createInitialState()

export function resetAdminMocks(): void {
  state = createInitialState()
}

export function adminMerchantFixtures(): AdminMerchantDto[] {
  return createInitialState().merchants
}

export function adminPromoCodeFixtures(): V1PromoCode[] {
  return createInitialState().promoCodes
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
  if (token === DEMO_EDITOR_TOKEN) {
    if (role === 'staff') return null
    return HttpResponse.json({ error: 'forbidden' }, { status: 403 })
  }
  return HttpResponse.json({ error: 'unauthorized' }, { status: 401, headers: { 'www-authenticate': 'Bearer' } })
}

export const adminHandlers = [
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

    const index = state.promoCodes.findIndex((p) => p.id === String(params['id']))
    if (index === -1) return HttpResponse.json({ error: 'promo code not found' }, { status: 404 })
    const [removed] = state.promoCodes.splice(index, 1)
    if (removed) {
      const merchant = state.merchants.find((m) => m.id === removed.merchant_id)
      if (merchant && merchant.promo_code_count > 0) {
        merchant.promo_code_count -= 1
      }
    }
    return new HttpResponse(null, { status: 204 })
  }),

  // Bridge «Открыть на витрине» (/m/<uuid>) in legacy mock / static-demo mode for our 5 admin UUIDs
  // without touching slug-based public fixtures.
  http.get(/\/api\/merchants\/(11111111-1111-4111-8111-11111111110[1-5])$/, ({ request }) => {
    const id = new URL(request.url).pathname.split('/').pop() ?? ''
    const merchant = state.merchants.find((m) => m.id === id)
    if (!merchant || !merchant.effective_visible) {
      return HttpResponse.json({ message: 'Not found' }, { status: 404 })
    }
    return HttpResponse.json({
      slug: merchant.id,
      name: merchant.name,
      logo_url: null,
      site_url: merchant.site_url,
      description: merchant.description ?? null,
      category: 'Еда и продукты',
      category_slug: 'food',
      updated_at: '2026-12-01T10:00:00Z',
      how_to_apply: [
        `Выберите подходящий промокод для ${merchant.name}`,
        'Скопируйте код и перейдите на сайт магазина',
        'Примените условия при оформлении заказа',
      ],
      faq: [],
      last_working_code_at: null,
      verification_enabled: merchant.effective_verification_enabled,
      verification_message: merchant.verification_message ?? null,
    })
  }),

  http.get(/\/api\/merchants\/(11111111-1111-4111-8111-11111111110[1-5])\/offers$/, ({ request }) => {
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
