import { tanstackStart } from '@tanstack/react-start/plugin/vite'
import viteReact from '@vitejs/plugin-react'
import { browserslistToTargets } from 'lightningcss'
import { nitro } from 'nitro/vite'
import { defineConfig } from 'vite'

// Browsers that shipped Baseline Widely available features as of 2026-11 (~30 months back); see AGENTS.md.
const cssTargets = browserslistToTargets(['chrome >= 125', 'edge >= 125', 'firefox >= 126', 'safari >= 17.5'])
const staticDemo = process.env['VITE_STATIC_DEMO'] === 'on'
const base = process.env['VITE_BASE_PATH'] || '/'

export default defineConfig({
  base,
  server: { port: 3000 },
  optimizeDeps: {
    include: ['@ui-sdk/react/alert-dialog', '@ui-sdk/react/switch'],
  },
  resolve: { tsconfigPaths: true },
  css: {
    transformer: 'lightningcss',
    lightningcss: { targets: cssTargets },
  },
  build: { cssMinify: 'lightningcss' },
  plugins: [
    tanstackStart({
      srcDirectory: 'src',
      router: {
        entry: 'app/router.tsx',
        routesDirectory: 'app/routes',
        generatedRouteTree: 'app/routeTree.gen.ts',
      },
      server: { entry: 'app/server.ts' },
      client: { entry: 'app/client.tsx' },
      ...(staticDemo
        ? {
            spa: {
              enabled: true,
              prerender: { outputPath: '/index.html' },
            },
          }
        : {}),
    }),
    nitro(),
    viteReact(),
  ],
})
