import type { z } from 'zod'

import { isMockApi } from './api-mode.ts'
import { logger } from './logger.ts'

export interface ApiErrorOptions {
  serverMessage?: string
  retryAfterSeconds?: number
}

export class ApiError extends Error {
  override readonly name = 'ApiError'
  readonly serverMessage?: string
  readonly retryAfterSeconds?: number

  constructor(
    readonly status: number,
    readonly path: string,
    options?: ApiErrorOptions,
  ) {
    super(`API ${status} on ${path}`)
    if (options?.serverMessage !== undefined) {
      this.serverMessage = options.serverMessage
    }
    if (options?.retryAfterSeconds !== undefined) {
      this.retryAfterSeconds = options.retryAfterSeconds
    }
  }
}

export class ApiContractError extends Error {
  override readonly name = 'ApiContractError'
  constructor(
    readonly path: string,
    readonly issues: z.core.$ZodIssue[],
  ) {
    super(`API response for ${path} does not match the contract`)
  }
}

export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404
}

/** Normalizes Vite's BASE_URL (including Storybook's relative `./` base) into a leading-slash path prefix without trailing slash (or `''` for root `/`). */
export function basePrefix(): string {
  const base = import.meta.env.BASE_URL ?? '/'
  if (base === '/') return ''
  if (base.startsWith('/')) return base.endsWith('/') ? base.slice(0, -1) : base
  if (typeof window !== 'undefined') {
    const pathname = new URL(base, window.location.href).pathname
    if (pathname === '/') return ''
    return pathname.endsWith('/') ? pathname.slice(0, -1) : pathname
  }
  return ''
}

/** Prefixes a root-relative public asset path (e.g. `/brands/ozon.svg`) with the active base path. */
export function publicAssetUrl(path: string): string {
  if (!path.startsWith('/')) return path
  const prefix = basePrefix()
  return prefix ? `${prefix}${path}` : path
}

export type SsrRequestHeaderReader = (name: string) => string | undefined

let ssrRequestHeaderReader: SsrRequestHeaderReader | undefined

export function registerSsrRequestHeaderReader(reader: SsrRequestHeaderReader | undefined): void {
  ssrRequestHeaderReader = reader
}

// SSR loaders run on the server and need an absolute URL; the browser uses the page origin and base path.
function apiBase(): string {
  if (import.meta.env.SSR) {
    return (
      process.env['API_ORIGIN'] ??
      (isMockApi ? `http://localhost:${process.env['PORT'] ?? 3000}` : 'http://127.0.0.1:8080')
    )
  }
  return basePrefix()
}

function extractSsrGuestCookie(rawCookie: string | undefined): string | undefined {
  if (!rawCookie) return undefined
  const kept: string[] = []
  for (const segment of rawCookie.split(';')) {
    const pair = segment.trimStart()
    const eqIdx = pair.indexOf('=')
    if (eqIdx <= 0) continue
    if (pair.slice(0, eqIdx).trim() !== 'pc_guest') continue
    kept.push(pair.replaceAll(/[\r\n]/g, ''))
  }
  return kept.length > 0 ? kept.join('; ') : undefined
}

function parseRetryAfterHeader(value: string | null): number | undefined {
  if (!value) return undefined
  const trimmed = value.trim()
  if (!/^\d+$/.test(trimmed)) return undefined
  const seconds = Number(trimmed)
  return Number.isSafeInteger(seconds) && seconds >= 1 ? seconds : undefined
}

async function readApiError(response: Response, path: string): Promise<ApiError> {
  let serverMessage: string | undefined
  let retryAfterSeconds = parseRetryAfterHeader(response.headers.get('retry-after'))

  try {
    const payload: unknown = await response.json()
    if (payload && typeof payload === 'object') {
      const record = payload as Record<string, unknown>
      if (typeof record['error'] === 'string' && record['error'].trim().length > 0) {
        serverMessage = record['error'].trim()
      } else if (typeof record['message'] === 'string' && record['message'].trim().length > 0) {
        serverMessage = record['message'].trim()
      }
      const rawRetry = record['retry_after_seconds']
      if (typeof rawRetry === 'number' && Number.isFinite(rawRetry) && rawRetry >= 1) {
        retryAfterSeconds = Math.ceil(rawRetry)
      }
    }
  } catch {
    // Non-JSON or empty error response body.
  }

  return new ApiError(response.status, path, { serverMessage, retryAfterSeconds })
}

export async function apiGet<Schema extends z.ZodType>(
  path: string,
  schema: Schema,
  init?: RequestInit,
): Promise<z.output<Schema>> {
  const ssrHeaders: Record<string, string> = {}
  if (import.meta.env.SSR && ssrRequestHeaderReader) {
    try {
      const forwardedFor = ssrRequestHeaderReader('x-forwarded-for')?.trim()
      if (forwardedFor) ssrHeaders['x-forwarded-for'] = forwardedFor
      const guestCookie = extractSsrGuestCookie(ssrRequestHeaderReader('cookie'))
      if (guestCookie) ssrHeaders['cookie'] = guestCookie
    } catch {
      // Outside an active SSR request context (e.g. build-time prerender or unit tests).
    }
  }

  const response = await fetch(`${apiBase()}/api${path}`, {
    credentials: 'same-origin',
    ...init,
    headers: { accept: 'application/json', ...ssrHeaders, ...init?.headers },
  })
  if (!response.ok) throw await readApiError(response, path)
  return parseContract(path, schema, await response.json())
}

export async function apiSend<Schema extends z.ZodType>(
  method: 'POST' | 'PUT' | 'PATCH' | 'DELETE',
  path: string,
  body: unknown,
  schema: Schema,
): Promise<z.output<Schema>> {
  const hasBody = body !== undefined
  const response = await fetch(`${apiBase()}/api${path}`, {
    method,
    credentials: 'same-origin',
    headers: {
      accept: 'application/json',
      ...(hasBody ? { 'content-type': 'application/json' } : {}),
    },
    ...(hasBody ? { body: JSON.stringify(body) } : {}),
  })
  if (!response.ok) throw await readApiError(response, path)
  return parseContract(path, schema, await response.json())
}

// ADR 0003: strict parse everywhere; a drifted contract must surface, not render wrong conditions.
function parseContract<Schema extends z.ZodType>(path: string, schema: Schema, data: unknown): z.output<Schema> {
  const result = schema.safeParse(data)
  if (result.success) return result.data
  logger.error('ApiContractError', { path, issues: result.error.issues })
  throw new ApiContractError(path, result.error.issues)
}
