const SAFE_REQUEST_HEADERS = ['accept', 'accept-language'] as const
const SAFE_RESPONSE_HEADERS = [
  'content-type',
  'cache-control',
  'etag',
  'last-modified',
  'allow',
  'retry-after',
  'ratelimit-limit',
  'ratelimit-remaining',
  'ratelimit-reset',
  'ratelimit-policy',
] as const
const DEFAULT_API_ORIGIN = 'http://127.0.0.1:8080'
const POST_ONLY_PATHS = new Set<string>(['/api/v1/guest/session', '/api/v1/submissions', '/api/v1/checks'])
const OFFER_FEEDBACK_PATH_RE =
  /^\/api\/v1\/offers\/[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\/feedback$/
const MAX_POST_BODY_BYTES = 64 * 1024

function isPostOnlyPath(pathname: string, rawPathname: string): boolean {
  if (POST_ONLY_PATHS.has(pathname) && pathname === rawPathname) {
    return true
  }
  return OFFER_FEEDBACK_PATH_RE.test(pathname) && OFFER_FEEDBACK_PATH_RE.test(rawPathname)
}

function rawPathnameOf(rawUrl: string): string | null {
  const match = /^[a-zA-Z][a-zA-Z\d+.-]*:\/\/[^/?#]+(\/[^?#]*)/.exec(rawUrl)
  return match?.[1] ?? null
}

function hasDotSegment(pathname: string): boolean {
  let decoded = pathname
  try {
    decoded = decodeURIComponent(pathname)
  } catch {
    return true
  }
  for (const segment of decoded.split(/[\\/]/)) {
    if (segment === '.' || segment === '..') return true
  }
  return false
}

function isSameOriginPost(request: Request, url: URL): boolean {
  const secFetchSite = request.headers.get('sec-fetch-site')
  if (secFetchSite !== null) {
    const normalized = secFetchSite.trim().toLowerCase()
    return normalized === 'same-origin' || normalized === 'none'
  }
  const originHeader = request.headers.get('origin')
  if (originHeader !== null && originHeader.trim() !== url.origin) {
    return false
  }
  return true
}

function extractGuestCookieHeader(rawCookie: string | null): string | null {
  if (!rawCookie) return null
  const kept: string[] = []
  for (const segment of rawCookie.split(';')) {
    const pair = segment.trimStart()
    const eqIdx = pair.indexOf('=')
    if (eqIdx <= 0) continue
    if (pair.slice(0, eqIdx).trim() !== 'pc_guest') continue
    kept.push(pair.replaceAll(/[\r\n]/g, ''))
  }
  return kept.length > 0 ? kept.join('; ') : null
}

async function readBoundedBody(request: Request, maxBytes: number): Promise<Uint8Array<ArrayBuffer> | null> {
  const contentLength = request.headers.get('content-length')
  if (contentLength !== null) {
    const parsed = Number(contentLength)
    if (Number.isFinite(parsed) && parsed > maxBytes) {
      return null
    }
  }
  if (!request.body) {
    return new Uint8Array(new ArrayBuffer(0))
  }

  const reader = request.body.getReader()
  const chunks: Uint8Array[] = []
  let total = 0
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      if (!value || value.byteLength === 0) continue
      total += value.byteLength
      if (total > maxBytes) {
        await reader.cancel().catch(() => {})
        return null
      }
      chunks.push(value)
    }
  } finally {
    reader.releaseLock()
  }

  const body = new Uint8Array(new ArrayBuffer(total))
  let offset = 0
  for (const chunk of chunks) {
    body.set(chunk, offset)
    offset += chunk.byteLength
  }
  return body
}

export async function proxyApiRequest(request: Request, apiOrigin?: string): Promise<Response | null> {
  const url = new URL(request.url)
  const rawPathname = rawPathnameOf(request.url) ?? url.pathname
  if (!rawPathname.startsWith('/api/v1/')) {
    return null
  }

  if (!url.pathname.startsWith('/api/v1/') || hasDotSegment(rawPathname)) {
    return Response.json({ error: 'not found' }, { status: 404 })
  }

  const method = request.method.toUpperCase()
  if (isPostOnlyPath(url.pathname, rawPathname)) {
    if (method !== 'POST') {
      return Response.json({ error: 'method not allowed' }, { status: 405, headers: { allow: 'POST' } })
    }
  } else if (method !== 'GET' && method !== 'HEAD') {
    return Response.json({ error: 'method not allowed' }, { status: 405, headers: { allow: 'GET, HEAD' } })
  }

  if (method === 'POST' && !isSameOriginPost(request, url)) {
    return Response.json({ error: 'cross-origin request rejected' }, { status: 403 })
  }

  const origin = (apiOrigin || process.env['API_ORIGIN'] || DEFAULT_API_ORIGIN).replace(/\/+$/, '')

  let target: URL
  try {
    target = new URL(`${url.pathname}${url.search}`, `${origin}/`)
  } catch {
    return Response.json({ error: 'invalid api origin' }, { status: 502 })
  }

  if (target.origin === url.origin) {
    return Response.json({ error: 'invalid api origin' }, { status: 502 })
  }

  if (!target.pathname.startsWith('/api/v1/')) {
    return Response.json({ error: 'not found' }, { status: 404 })
  }

  const headers = new Headers()
  for (const name of SAFE_REQUEST_HEADERS) {
    const value = request.headers.get(name)
    if (value) headers.set(name, value)
  }

  const guestCookies = extractGuestCookieHeader(request.headers.get('cookie'))
  if (guestCookies) {
    headers.set('cookie', guestCookies)
  }

  let postBody: Uint8Array<ArrayBuffer> | undefined
  if (method === 'POST') {
    const body = await readBoundedBody(request, MAX_POST_BODY_BYTES)
    if (body === null) {
      return Response.json({ error: 'request body exceeds 64 KiB' }, { status: 413 })
    }
    postBody = body
    if (body.byteLength > 0) {
      const contentType = request.headers.get('content-type')
      if (contentType) headers.set('content-type', contentType)
    }
  }

  let upstream: Response
  try {
    upstream = await fetch(target, {
      method,
      headers,
      ...(postBody !== undefined ? { body: postBody } : {}),
      signal: request.signal,
      redirect: 'manual',
    })
  } catch {
    return Response.json({ error: 'upstream unavailable' }, { status: 502 })
  }

  const responseHeaders = new Headers()
  for (const name of SAFE_RESPONSE_HEADERS) {
    const value = upstream.headers.get(name)
    if (value) responseHeaders.set(name, value)
  }
  if (typeof upstream.headers.getSetCookie === 'function') {
    for (const setCookie of upstream.headers.getSetCookie()) {
      if (setCookie.startsWith('pc_guest=')) {
        responseHeaders.append('set-cookie', setCookie)
      }
    }
  }

  return new Response(upstream.body, {
    status: upstream.status,
    headers: responseHeaders,
  })
}
