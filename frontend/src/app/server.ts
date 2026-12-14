import { getRequestHeader } from '@tanstack/react-start/server'
import handler, { createServerEntry } from '@tanstack/react-start/server-entry'

import { registerSsrRequestHeaderReader } from '@/common/http.ts'

import { proxyApiRequest } from './api-proxy.ts'

if (import.meta.env.VITE_STATIC_DEMO !== 'on') {
  registerSsrRequestHeaderReader((name) => getRequestHeader(name))
}

// SSR loaders fetch from the server, which the browser service worker cannot see (ADR 0001).
// Dynamic import keeps MSW out of production bundles.
if (import.meta.env.VITE_API_MOCKS === 'on' && import.meta.env.VITE_STATIC_DEMO !== 'on') {
  const { startServerMocks } = await import('./integrations/mocks/node.ts')
  startServerMocks()
}

export default createServerEntry({
  async fetch(request, opts) {
    if (import.meta.env.VITE_API_MOCKS !== 'on' && import.meta.env.VITE_STATIC_DEMO !== 'on') {
      const proxied = await proxyApiRequest(request)
      if (proxied) return proxied
    }
    return handler.fetch(request, opts)
  },
})
