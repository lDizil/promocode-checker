import type { z } from 'zod'

import { isMockApi } from './api-mode.ts'
import { logger } from './logger.ts'

export class ApiError extends Error {
  override readonly name = 'ApiError'
  constructor(
    readonly status: number,
    readonly path: string,
  ) {
    super(`API ${status} on ${path}`)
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
    } catch {
      // Outside an active SSR request context (e.g. build-time prerender or unit tests).
    }
  }

  const response = await fetch(`${apiBase()}/api${path}`, {
    ...init,
    headers: { accept: 'application/json', ...ssrHeaders, ...init?.headers },
  })
  if (!response.ok) throw new ApiError(response.status, path)
  return parseContract(path, schema, await response.json())
}

export async function apiSend<Schema extends z.ZodType>(
  method: 'POST' | 'PUT' | 'PATCH' | 'DELETE',
  path: string,
  body: unknown,
  schema: Schema,
): Promise<z.output<Schema>> {
  const response = await fetch(`${apiBase()}/api${path}`, {
    method,
    headers: { accept: 'application/json', 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!response.ok) throw new ApiError(response.status, path)
  return parseContract(path, schema, await response.json())
}

// ADR 0003: strict parse everywhere; a drifted contract must surface, not render wrong conditions.
function parseContract<Schema extends z.ZodType>(path: string, schema: Schema, data: unknown): z.output<Schema> {
  const result = schema.safeParse(data)
  if (result.success) return result.data
  logger.error('ApiContractError', { path, issues: result.error.issues })
  throw new ApiContractError(path, result.error.issues)
}
