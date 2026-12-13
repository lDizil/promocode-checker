import { icons, type IconGlyph } from '@/common/ui/Icon/index.ts'

export interface AdminNavItem {
  label: string
  to: '/admin/merchants'
  icon: IconGlyph
}

// Declarative nav registry: future BR-817 sections (submissions, manual checks) plug in here as one entry.
export const ADMIN_NAV: readonly AdminNavItem[] = [{ label: 'Магазины', to: '/admin/merchants', icon: icons.Store }]
