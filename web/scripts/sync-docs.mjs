// Copies the OpenAPI spec into web/public so the docs portal's API-reference
// viewer can fetch it same-origin.
//
// NOTE: the portal's prose content is NO LONGER mirrored from the repo-root
// docs/ folder. Those are internal engineering docs (contributor-facing). The
// user-facing portal content is authored directly in src/content/portal/*.md
// and committed to the repo — it does not need syncing. This script now only
// stages the API spec. Run by the predev/prebuild hooks; also `pnpm docs:sync`.
import { cpSync, mkdirSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = join(here, '..')
const repoRoot = join(webRoot, '..')

const specSrc = join(repoRoot, 'openapi', 'aiforge.yaml')
const specDst = join(webRoot, 'public', 'openapi', 'aiforge.yaml')

mkdirSync(dirname(specDst), { recursive: true })
cpSync(specSrc, specDst)

console.log(
  'docs:sync — OpenAPI spec -> public/openapi (portal content lives in src/content/portal)',
)
