import { execFileSync } from 'node:child_process'
import { copyFileSync, cpSync, existsSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const frontendDir = resolve(fileURLToPath(new URL('..', import.meta.url)))
const outDir = join(frontendDir, 'dist-pages')
const spaPublicDir = join(frontendDir, '.output', 'public')
const storybookOutDir = join(outDir, 'storybook')

function normalizeBasePath(raw) {
  const trimmed = (raw ?? '/').trim()
  if (!trimmed || trimmed === '/') return '/'
  const withLeading = trimmed.startsWith('/') ? trimmed : `/${trimmed}`
  return withLeading.endsWith('/') ? withLeading : `${withLeading}/`
}

const basePath = normalizeBasePath(process.env['PAGES_BASE_PATH'] ?? process.env['VITE_BASE_PATH'])
const storybookBasePath = `${basePath}storybook/`

function run(bin, args, extraEnv) {
  execFileSync(bin, args, {
    cwd: frontendDir,
    stdio: 'inherit',
    env: { ...process.env, ...extraEnv },
  })
}

const binExt = process.platform === 'win32' ? '.cmd' : ''
const viteBin = join(frontendDir, 'node_modules', '.bin', `vite${binExt}`)
const storybookBin = join(frontendDir, 'node_modules', '.bin', `storybook${binExt}`)

rmSync(outDir, { recursive: true, force: true })
mkdirSync(outDir, { recursive: true })

console.log(`Building static mock UI (base=${basePath})...`)
run(viteBin, ['build'], {
  VITE_STATIC_DEMO: 'on',
  VITE_API_MOCKS: 'on',
  VITE_BASE_PATH: basePath,
})

const indexHtml = join(spaPublicDir, 'index.html')
if (!existsSync(indexHtml)) {
  throw new Error(`Expected static SPA shell at ${indexHtml}`)
}

cpSync(spaPublicDir, outDir, { recursive: true })
// SPA client-side routing fallback on GitHub Pages for direct navigation to nested routes.
copyFileSync(indexHtml, join(outDir, '404.html'))
writeFileSync(join(outDir, '.nojekyll'), '')

console.log(`Building Storybook (base=${storybookBasePath})...`)
run(storybookBin, ['build', '--quiet', '--output-dir', storybookOutDir], {
  VITE_BASE_PATH: storybookBasePath,
})

console.log(`GitHub Pages bundle ready at ${outDir}`)
