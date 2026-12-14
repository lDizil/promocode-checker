import { icons, type IconGlyph } from '@/common/ui/Icon/index.ts'

import type { AdminRole } from '../api/admin.dto.ts'

export type AdminNavRoute = '/admin/merchants' | '/admin/submissions' | '/admin/offers'

export interface AdminNavItem {
  label: string
  to: AdminNavRoute
  icon: IconGlyph
  roles: readonly AdminRole[]
}

export const ADMIN_NAV: readonly AdminNavItem[] = [
  { label: 'Магазины', to: '/admin/merchants', icon: icons.Store, roles: ['admin'] },
  { label: 'Заявки', to: '/admin/submissions', icon: icons.Send, roles: ['admin', 'editor'] },
  { label: 'Офферы', to: '/admin/offers', icon: icons.Ticket, roles: ['admin', 'editor'] },
]

export function getAdminNavForRole(role: AdminRole): readonly AdminNavItem[] {
  return ADMIN_NAV.filter((item) => item.roles.includes(role))
}

export function getAdminHomeRoute(role: AdminRole): '/admin/merchants' | '/admin/submissions' {
  return role === 'admin' ? '/admin/merchants' : '/admin/submissions'
}
