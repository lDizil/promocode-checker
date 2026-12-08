interface ImportMetaEnv {
  /** `on` serves the API from MSW in the browser and on the SSR server. */
  readonly VITE_API_MOCKS?: 'on' | 'off'
  /** `on` builds a static client-only SPA bundle for GitHub Pages (no Node server). */
  readonly VITE_STATIC_DEMO?: 'on' | 'off'
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
