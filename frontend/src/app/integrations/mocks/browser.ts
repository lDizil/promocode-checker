import { setupWorker } from 'msw/browser'

import { publicAssetUrl } from '@/common/http.ts'

import { handlers } from './handlers.ts'

export async function startBrowserMocks(): Promise<void> {
  await setupWorker(...handlers).start({
    onUnhandledFrame: 'bypass',
    quiet: true,
    serviceWorker: { url: publicAssetUrl('/mockServiceWorker.js') },
  })
}
