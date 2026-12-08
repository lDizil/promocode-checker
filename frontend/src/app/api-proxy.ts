const SAFE_REQUEST_HEADERS = ['accept', 'accept-language'] as const
const SAFE_RESPONSE_HEADERS = ['content-type', 'cache-control', 'etag', 'last-modified'] as const
const DEFAULT_API_ORIGIN = 'http://127.0.0.1:8080'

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

export async function proxyApiRequest(request: Request, apiOrigin?: string): Promise<Response | null> {
  const url = new URL(request.url)
  const rawPathname = rawPathnameOf(request.url) ?? url.pathname
  if (!rawPathname.startsWith('/api/v1/')) {
    return null
  }

  const method = request.method.toUpperCase()
  if (method !== 'GET' && method !== 'HEAD') {
    return Response.json({ error: 'method not allowed' }, { status: 405, headers: { allow: 'GET, HEAD' } })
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

  if (!url.pathname.startsWith('/api/v1/') || !target.pathname.startsWith('/api/v1/') || hasDotSegment(rawPathname)) {
    return Response.json({ error: 'not found' }, { status: 404 })
  }

  const headers = new Headers()
  for (const name of SAFE_REQUEST_HEADERS) {
    const value = request.headers.get(name)
    if (value) headers.set(name, value)
  }

  let upstream: Response
  try {
    upstream = await fetch(target, {
      method,
      headers,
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

  return new Response(upstream.body, {
    status: upstream.status,
    headers: responseHeaders,
  })
}
