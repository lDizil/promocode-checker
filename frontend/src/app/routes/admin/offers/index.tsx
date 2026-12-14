import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { v1UuidSchema } from '@/common/catalog-v1.ts'
import { adminOfferKindDto, type AdminOffersSearchParams } from '@/modules/admin/index.ts'
import { AdminOffersPage } from '@/pages/admin-offers.tsx'

const searchSchema = z.object({
  q: z.string().max(100).optional().catch(undefined),
  kind: adminOfferKindDto.optional().catch(undefined),
  category: z.string().max(64).optional().catch(undefined),
  merchantId: v1UuidSchema.optional().catch(undefined),
  ended: z.enum(['hide']).optional().catch(undefined),
  offset: z.coerce.number().int().min(0).max(10_000).optional().catch(undefined),
})

export const Route = createFileRoute('/admin/offers/')({
  validateSearch: (raw): AdminOffersSearchParams => {
    const parsed = searchSchema.safeParse(raw)
    return parsed.success ? parsed.data : {}
  },
  head: () => ({
    meta: [{ title: 'Офферы · Админка — Рабочий код' }, { name: 'robots', content: 'noindex, nofollow' }],
  }),
  component: AdminOffersRoute,
})

function AdminOffersRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <AdminOffersPage
      search={search}
      onSearchChange={(next) => navigate({ search: next, replace: true, resetScroll: false })}
    />
  )
}
