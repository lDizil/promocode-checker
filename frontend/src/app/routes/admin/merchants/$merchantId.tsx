import { createFileRoute, notFound } from '@tanstack/react-router'

import { isV1Uuid } from '@/common/catalog-v1.ts'
import { AdminMerchantDetailPage } from '@/pages/admin-merchant-detail.tsx'

export const Route = createFileRoute('/admin/merchants/$merchantId')({
  beforeLoad: ({ params: { merchantId } }) => {
    if (!isV1Uuid(merchantId)) {
      throw notFound()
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
