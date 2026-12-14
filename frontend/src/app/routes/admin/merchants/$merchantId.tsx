import { createFileRoute, notFound, redirect } from '@tanstack/react-router'

import { isV1Uuid } from '@/common/catalog-v1.ts'
import { adminQueries } from '@/modules/admin/index.ts'
import { AdminMerchantDetailPage } from '@/pages/admin-merchant-detail.tsx'

export const Route = createFileRoute('/admin/merchants/$merchantId')({
  beforeLoad: async ({ params: { merchantId }, context: { queryClient } }) => {
    if (!isV1Uuid(merchantId)) {
      throw notFound()
    }
    const session = await queryClient.ensureQueryData(adminQueries.session())
    if (session.authenticated && session.role === 'editor') {
      throw redirect({ to: '/admin/submissions', replace: true })
    }
  },
  head: () => ({
    meta: [{ title: 'Карточка магазина · Админка — Рабочий код' }, { name: 'robots', content: 'noindex, nofollow' }],
  }),
  component: AdminMerchantDetailRoute,
})

function AdminMerchantDetailRoute() {
  const { merchantId } = Route.useParams()
  return <AdminMerchantDetailPage key={merchantId} merchantId={merchantId} />
}
