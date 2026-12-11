// Post-build prerender of the PUBLIC routes (landing + docs) to static HTML.
//
// Why: the app is a client-rendered SPA, so a crawler that does not execute JS
// (most AI answer-engine bots: GPTBot, ClaudeBot, PerplexityBot, …) sees an
// empty <div id="root">. This step loads each public route in a real headless
// browser, lets React render, and writes the resulting HTML — content + <Seo>
// meta + JSON-LD baked in — back into dist/. The app stays a SPA; only the
// public surfaces get a static HTML snapshot. Auth/app routes are NOT
// prerendered (they are private, and robots.txt disallows them).
//
// Runs after `vite build` (see the `build:seo` script and the Dockerfile build
// stage). It is deliberately fail-soft: if no browser is available it warns and
// exits 0, leaving the plain SPA build intact rather than breaking the build.
//
// Chrome resolution: uses PUPPETEER_EXECUTABLE_PATH when set (e.g. the alpine
// `chromium` package in the Docker build stage), otherwise puppeteer's bundled
// download (local dev). Route list is derived from src/content/portal/*.md, the
// same source as gen-seo.mjs.
import { readdirSync, readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = join(here, '..')
const distDir = join(webRoot, 'dist')
const portalDir = join(webRoot, 'src', 'content', 'portal')

if (!existsSync(join(distDir, 'index.html'))) {
  console.error('prerender — dist/index.html missing; run `vite build` first. Skipping.')
  process.exit(0)
}

const slugs = readdirSync(portalDir)
  .filter((f) => f.endsWith('.md'))
  .map((f) => f.replace(/\.md$/, ''))

const routes = [
  '/',
  '/docs',
  '/docs/sdk',
  '/docs/api',
  ...slugs.map((s) => `/docs/${s}`),
]

async function main() {
  let Prerenderer, Puppeteer
  try {
    Prerenderer = (await import('@prerenderer/prerenderer')).default
    Puppeteer = (await import('@prerenderer/renderer-puppeteer')).default
  } catch (e) {
    console.warn(`prerender — prerender deps not installed (${e.message}); skipping.`)
    process.exit(0)
  }

  const prerenderer = new Prerenderer({
    staticDir: distDir,
    renderer: new Puppeteer({
      renderAfterTime: 1500, // public pages render synchronously (no API calls)
      launchOptions: {
        executablePath: process.env.PUPPETEER_EXECUTABLE_PATH || undefined,
        // --no-sandbox: required in containers / WSL where user namespaces are
        // unavailable. This browser only renders our own trusted build.
        args: ['--no-sandbox', '--disable-setuid-sandbox', '--disable-dev-shm-usage'],
      },
    }),
  })

  try {
    await prerenderer.initialize()
  } catch (e) {
    console.warn(`prerender — could not launch a browser (${e.message}); skipping.`)
    process.exit(0)
  }

  try {
    const rendered = await prerenderer.renderRoutes(routes)
    for (const r of rendered) {
      const outPath =
        r.route === '/'
          ? join(distDir, 'index.html')
          : join(distDir, r.route.replace(/^\//, ''), 'index.html')
      mkdirSync(dirname(outPath), { recursive: true })
      writeFileSync(outPath, r.html.trim() + '\n')
    }
    console.log(`prerender — wrote ${rendered.length} static routes into dist/`)
  } finally {
    prerenderer.destroy()
  }
}

main().catch((e) => {
  // Never fail the build on a prerender error — ship the SPA build instead.
  console.warn(`prerender — failed (${e.message}); shipping SPA build unchanged.`)
  process.exit(0)
})
