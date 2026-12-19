import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { checkQueries } from '@/modules/check/index.ts'
import { PublicCheckPage } from '@/pages/check.tsx'

export const Route = createFileRoute('/check')({
  validateSearch: z.object({
    m: z.string().optional().catch(undefined),
    code: z.string().optional().catch(undefined),
  }),
  loader: async ({ context: { queryClient } }) => {
    await queryClient.ensureQueryData(checkQueries.merchants()).catch(() => undefined)
  },
  head: () => ({
    meta: [
      { title: 'Проверить код — Рабочий код' },
      {
        name: 'description',
        content:
          'Проверьте промокод в реальной корзине магазина без оплаты — покажем скидку, условия или точную причину отказа.',
      },
    ],
  }),
  component: CheckRoute,
})

function CheckRoute() {
  const { m, code } = Route.useSearch()
  return <PublicCheckPage initialMerchant={m} initialCode={code} />
}
