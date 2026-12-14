import { Link, useRouterState } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'

import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Logo } from '@/common/ui/Logo/index.ts'
import { NavItem } from '@/common/ui/NavItem/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'
import { ThemeToggle, type ThemeValue } from '@/common/ui/ThemeToggle/index.ts'
import { useThemePreference } from '@/modules/theme/index.ts'

import type { AdminPrincipal, AdminRole } from '../api/admin.dto.ts'
import { ADMIN_ROLE_LABELS, formatAdminDateTime } from '../model/admin.ts'
import { getAdminHomeRoute, getAdminNavForRole } from './admin-nav.ts'
import styles from './AdminShell.module.css'

export interface AdminShellProps {
  children: ReactNode
  principal?: AdminPrincipal | null
  role?: AdminRole | null
  onLogout?: () => void
  loggingOut?: boolean
}

function SessionSummary({
  principal,
  role,
  onLogout,
  loggingOut,
}: {
  principal: AdminPrincipal
  role: AdminRole
  onLogout?: () => void
  loggingOut?: boolean
}) {
  const title = principal.kind === 'jwt' ? principal.subject : 'Серверный токен'
  const meta =
    principal.kind === 'jwt'
      ? principal.expiresAt
        ? `До ${formatAdminDateTime(new Date(principal.expiresAt))}`
        : `JWT · роль ${role}`
      : `Break-glass · роль ${role}`

  return (
    <div className={styles.sessionCard}>
      <div className={styles.sessionMeta}>
        <div className={styles.sessionHeaderRow}>
          <span className={`text-caption ${styles.sessionLabel}`}>Активная сессия</span>
          <Tag tone={role === 'admin' ? 'partner' : 'merchant'}>{ADMIN_ROLE_LABELS[role]}</Tag>
        </div>
        <span className={`text-body-sm-strong ${styles.sessionSubject}`} title={title}>
          {title}
        </span>
        <span className={`text-caption ${styles.sessionExpiry}`}>{meta}</span>
      </div>
      {onLogout && (
        <Button variant="secondary" size="sm" icon={icons.LogOut} loading={loggingOut} block onClick={onLogout}>
          Выйти
        </Button>
      )}
    </div>
  )
}

export function AdminShell({ children, principal, role, onLogout, loggingOut = false }: AdminShellProps) {
  const [theme, saveTheme] = useThemePreference()
  const [menuOpen, setMenuOpen] = useState(false)
  const pathname = useRouterState({ select: (state) => state.location.pathname })

  const activeRole: AdminRole = role ?? 'admin'
  const homeTo = principal ? getAdminHomeRoute(activeRole) : '/admin'
  const visibleNav = getAdminNavForRole(activeRole)

  const changeTheme = (next: ThemeValue) => {
    void saveTheme(next)
  }

  const navLinks = (size: 'md' | 'lg', onNavigate?: () => void) => (
    <nav className={styles.nav} aria-label="Разделы админки">
      {visibleNav.map((item) => {
        const active = pathname === item.to || pathname.startsWith(`${item.to}/`)
        return (
          <NavItem
            key={item.to}
            href={item.to}
            icon={item.icon}
            size={size}
            active={active}
            renderLink={(props) => (
              <Link {...props} to={item.to} onClick={onNavigate}>
                {props.children}
              </Link>
            )}
          >
            {item.label}
          </NavItem>
        )
      })}
    </nav>
  )

  return (
    <div className={styles.root}>
      <div className={styles.layout}>
        <aside className={styles.sidebar} aria-label="Навигация админки">
          <div className={styles.sidebarBrand}>
            <Logo
              href={homeTo}
              renderLink={(props) => (
                <Link {...props} to={homeTo}>
                  {props.children}
                </Link>
              )}
            />
            <div className={styles.brandBadges}>
              <Tag tone="partner">Админка</Tag>
              {principal && <Tag tone={activeRole === 'admin' ? 'neutral' : 'merchant'}>{activeRole}</Tag>}
            </div>
          </div>

          {principal && <div className={styles.sidebarNav}>{navLinks('md')}</div>}

          <div className={styles.sidebarFooter}>
            <Link to="/" className={`text-body-sm ${styles.backToSite}`}>
              <Icon icon={icons.ArrowLeft} size={16} />
              <span>На сайт</span>
            </Link>
            {principal && (
              <SessionSummary principal={principal} role={activeRole} onLogout={onLogout} loggingOut={loggingOut} />
            )}
          </div>
        </aside>

        <div className={styles.frame}>
          <header className={styles.header}>
            <div className={styles.headerBrand}>
              <Logo
                href={homeTo}
                renderLink={(props) => (
                  <Link {...props} to={homeTo}>
                    {props.children}
                  </Link>
                )}
              />
              <Tag tone="partner">Админка</Tag>
            </div>
            <IconButton
              icon={icons.Menu}
              label="Меню админки"
              variant="secondary"
              size="sm"
              onClick={() => setMenuOpen(true)}
            />
          </header>

          <div className={styles.topbar}>
            <span className={`text-overline ${styles.topbarTitle}`}>Панель управления каталогом</span>
            <div className={styles.topbarActions}>
              <Link to="/" className={`text-body-sm ${styles.topbarSiteLink}`}>
                <Icon icon={icons.ArrowLeft} size={16} />
                <span>На витрину</span>
              </Link>
              <ThemeToggle variant="pill" value={theme} onChange={changeTheme} />
            </div>
          </div>

          <div className={styles.content}>{children}</div>
        </div>
      </div>

      <Drawer open={menuOpen} onOpenChange={setMenuOpen} side="start" label="Меню админки">
        <div className={styles.drawerTop}>
          <div className={styles.headerBrand}>
            <Logo
              href={homeTo}
              renderLink={(props) => (
                <Link {...props} to={homeTo} onClick={() => setMenuOpen(false)}>
                  {props.children}
                </Link>
              )}
            />
          </div>
          <IconButton
            icon={icons.X}
            label="Закрыть меню"
            variant="secondary"
            size="sm"
            onClick={() => setMenuOpen(false)}
          />
        </div>

        {principal && <div className={styles.drawerNav}>{navLinks('lg', () => setMenuOpen(false))}</div>}

        <div className={styles.drawerMeta}>
          <Link to="/" className={`text-body-sm ${styles.backToSite}`} onClick={() => setMenuOpen(false)}>
            <Icon icon={icons.ArrowLeft} size={16} />
            <span>Вернуться на сайт</span>
          </Link>
          {principal && (
            <SessionSummary
              principal={principal}
              role={activeRole}
              onLogout={() => {
                setMenuOpen(false)
                onLogout?.()
              }}
              loggingOut={loggingOut}
            />
          )}
        </div>

        <div className={styles.drawerTheme}>
          <span className={`text-caption ${styles.themeLabel}`}>Тема оформления</span>
          <ThemeToggle variant="segmented" value={theme} onChange={changeTheme} />
        </div>
      </Drawer>
    </div>
  )
}
