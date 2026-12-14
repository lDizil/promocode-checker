import { createFileRoute, redirect } from '@tanstack/react-router'

import { adminQueries } from '@/modules/admin/index.ts'

export const Route = createFileRoute('/admin/')({
  beforeLoad: async ({ context: { queryClient } }) => {
    const session = await queryClient.ensureQueryData(adminQueries.session())
    if (session.authenticated && session.role === 'editor') {
      throw redirect({ to: '/admin/submissions', replace: true })
    }
    throw redirect({ to: '/admin/merchants', replace: true })
  },
})
