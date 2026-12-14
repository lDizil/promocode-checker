import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { v1UuidSchema } from '@/common/catalog-v1.ts'
import { type AdminSubmissionsSearchParams } from '@/modules/admin/index.ts'
import { AdminSubmissionsPage } from '@/pages/admin-submissions.tsx'

const searchSchema = z.object({
  q: z.string().max(100).optional().catch(undefined),
  status: z.enum(['pending', 'published', 'rejected', 'all']).optional().catch(undefined),
  personal: z.enum(['only', 'clean']).optional().catch(undefined),
  merchantId: v1UuidSchema.optional().catch(undefined),
  offset: z.coerce.number().int().min(0).max(10_000).optional().catch(undefined),
})

export const Route = createFileRoute('/admin/submissions/')({
  validateSearch: (raw): AdminSubmissionsSearchParams => {
    const parsed = searchSchema.safeParse(raw)
    return parsed.success ? parsed.data : {}
  },
  head: () => ({
    meta: [{ title: 'Заявки · Админка — Рабочий код' }, { name: 'robots', content: 'noindex, nofollow' }],
  }),
  component: AdminSubmissionsRoute,
})

function AdminSubmissionsRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <AdminSubmissionsPage
      search={search}
      onSearchChange={(next) => navigate({ search: next, replace: true, resetScroll: false })}
    />
  )
}
