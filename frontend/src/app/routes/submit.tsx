import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { apiFeatures } from '@/common/api-mode.ts'
import { merchantQueries } from '@/modules/merchant/index.ts'
import { SubmitPage } from '@/pages/submit.tsx'

export const Route = createFileRoute('/submit')({
  // `/submit?m=samokat` (or `?merchant=...&code=...&value=...`) pre-fills the form (DESIGN_SPEC 4.9 / BR-828).
  validateSearch: z.object({
    m: z.string().optional().catch(undefined),
    merchant: z.string().optional().catch(undefined),
    code: z.string().optional().catch(undefined),
    value: z.string().optional().catch(undefined),
  }),
  loader: async ({ context: { queryClient } }) => {
    if (!apiFeatures.submissions) return
    await queryClient.ensureQueryData(merchantQueries.list())
  },
  head: () => ({
    meta: [
      { title: 'Прислать код | Рабочий код' },
      {
        name: 'description',
        content: 'Поделитесь рабочим промокодом или акцией — проверим условия и опубликуем на странице магазина.',
      },
    ],
  }),
  component: SubmitRoute,
})

function SubmitRoute() {
  const { m, merchant, code, value } = Route.useSearch()
  return <SubmitPage prefillMerchantSlug={m ?? merchant} prefillCode={code} prefillValue={value} />
}
