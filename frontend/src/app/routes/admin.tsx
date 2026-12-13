import { createFileRoute, Outlet } from '@tanstack/react-router'

import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import { adminQueries, AdminShell, useAdminLogout, useAdminSession } from '@/modules/admin/index.ts'
import { AdminLoginPage } from '@/pages/admin-login.tsx'

export const Route = createFileRoute('/admin')({
  loader: async ({ context: { queryClient } }) => {
    await queryClient.ensureQueryData(adminQueries.session())
  },
  head: () => ({
    meta: [{ title: 'Админка — Рабочий код' }, { name: 'robots', content: 'noindex, nofollow' }],
  }),
  component: AdminLayoutRoute,
})

function AdminLayoutRoute() {
  const sessionQuery = useAdminSession()
  const logoutMutation = useAdminLogout()
  const session = sessionQuery.data

  if (sessionQuery.isPending && !session) {
    return (
      <AdminShell>
        <div style={{ display: 'grid', gap: 16, maxInlineSize: 480, marginInline: 'auto', paddingBlockStart: 48 }}>
          <Skeleton height={40} />
          <Skeleton height={180} />
        </div>
      </AdminShell>
    )
  }

  if (!session?.authenticated) {
    return (
      <AdminShell>
        <AdminLoginPage sessionReason={session?.reason} />
      </AdminShell>
    )
  }

  return (
    <AdminShell
      principal={session.principal}
      loggingOut={logoutMutation.isPending}
      onLogout={() => logoutMutation.mutate()}
    >
      <Outlet />
    </AdminShell>
  )
}
