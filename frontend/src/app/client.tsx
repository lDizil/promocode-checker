import { StartClient } from '@tanstack/react-start/client'
import { StrictMode } from 'react'
import { hydrateRoot } from 'react-dom/client'

// Dynamic import keeps MSW out of production bundles.
if (import.meta.env.VITE_API_MOCKS === 'on') {
  const { startBrowserMocks } = await import('./integrations/mocks/browser.ts')
  await startBrowserMocks()
}

hydrateRoot(
  document,
  <StrictMode>
    <StartClient />
  </StrictMode>,
  // Static GitHub Pages demo reuses one shell HTML (404.html) across routes and saved theme cookies.
  import.meta.env.VITE_STATIC_DEMO === 'on' ? { onRecoverableError: () => {} } : undefined,
)
