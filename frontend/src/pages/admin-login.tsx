import { AdminLoginCard, useAdminLogin } from '@/modules/admin/index.ts'

export interface AdminLoginPageProps {
  sessionReason?: 'missing' | 'expired' | 'forbidden' | 'unavailable'
}

export function AdminLoginPage({ sessionReason }: AdminLoginPageProps) {
  const loginMutation = useAdminLogin()
  const serverError =
    loginMutation.data && !loginMutation.data.ok
      ? loginMutation.data.message
      : loginMutation.isError
        ? 'Не удалось выполнить вход. Попробуйте ещё раз.'
        : null

  return (
    <main>
      <AdminLoginCard
        onSubmit={(token) => loginMutation.mutate(token)}
        pending={loginMutation.isPending}
        error={serverError}
        sessionReason={sessionReason}
      />
    </main>
  )
}
