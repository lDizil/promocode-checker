import { createServerFn } from '@tanstack/react-start'
import { getCookie, setCookie } from '@tanstack/react-start/server'
import { z } from 'zod'

export const themePreference = z.enum(['system', 'light', 'dark'])
export type ThemePreference = z.infer<typeof themePreference>

const COOKIE = 'theme'
const YEAR_S = 60 * 60 * 24 * 365

const getServerThemePreference = createServerFn({ method: 'GET' }).handler((): ThemePreference => {
  const parsed = themePreference.safeParse(getCookie(COOKIE))
  return parsed.success ? parsed.data : 'system'
})

export const saveThemePreference = createServerFn({ method: 'POST' })
  .validator(themePreference)
  .handler(({ data }) => {
    setCookie(COOKIE, data, { path: '/', maxAge: YEAR_S, sameSite: 'lax' })
    return data
  })

export function readClientTheme(): ThemePreference {
  if (typeof document === 'undefined') return 'system'
  const raw = document.cookie
    .split('; ')
    .find((entry) => entry.startsWith(`${COOKIE}=`))
    ?.slice(COOKIE.length + 1)
  if (!raw) return 'system'
  try {
    const parsed = themePreference.safeParse(decodeURIComponent(raw))
    return parsed.success ? parsed.data : 'system'
  } catch {
    return 'system'
  }
}

export function writeClientTheme(data: ThemePreference): void {
  if (typeof document === 'undefined') return
  document.cookie = `${COOKIE}=${encodeURIComponent(data)}; path=/; max-age=${YEAR_S}; samesite=lax`
}

// Read on the server during SSR so <html data-theme> is right before paint (ADR 0001).
// In static demo builds (no Node server), read from the browser cookie instead.
export async function getThemePreference(): Promise<ThemePreference> {
  if (import.meta.env.VITE_STATIC_DEMO === 'on') return readClientTheme()
  return getServerThemePreference()
}
