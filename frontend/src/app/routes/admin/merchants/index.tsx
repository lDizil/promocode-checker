import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'

import { adminMerchantVisibilityDto, adminQueries, type AdminMerchantsSearchParams } from '@/modules/admin/index.ts'
import { AdminMerchantsPage } from '@/pages/admin-merchants.tsx'

const searchSchema = z.object({
  q: z.string().max(100).optional().catch(undefined),
  status: adminMerchantVisibilityDto.optional().catch(undefined),
  verification: z.enum(['on', 'off']).optional().catch(undefined),
  offset: z.coerce.number().int().min(0).max(10_000).optional().catch(undefined),
})

export const Route = createFileRoute('/admin/merchants/')({
  validateSearch: (raw): AdminMerchantsSearchParams => {
    const parsed = searchSchema.safeParse(raw)
    return parsed.success ? parsed.data : {}
  },
  beforeLoad: async ({ context: { queryClient } }) => {
    const session = await queryClient.ensureQueryData(adminQueries.session())
    if (session.authenticated && session.role === 'editor') {
      throw redirect({ to: '/admin/submissions', replace: true })
    }
  },
  head: () => ({
    meta: [{ title: 'Магазины · Админка — Рабочий код' }, { name: 'robots', content: 'noindex, nofollow' }],
  }),
  component: AdminMerchantsRoute,
})

function AdminMerchantsRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <AdminMerchantsPage
      search={search}
      onSearchChange={(next) => navigate({ search: next, replace: true, resetScroll: false })}
    />
  )
}
