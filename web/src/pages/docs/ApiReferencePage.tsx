import { createElement, useEffect, useState } from 'react'
import { useResolvedTheme } from '../../stores/theme'
import { Seo } from '../../components/Seo'

// The API reference is RapiDoc (a self-contained web component) pointed at the
// OpenAPI spec that scripts/sync-docs.mjs copies into /public. RapiDoc bundles
// its own renderer, so nothing is fetched from a CDN; the spec is served
// same-origin. The 2MB element is imported lazily so it only loads on this
// route. Rendered via createElement to sidestep JSX intrinsic-element typing.
export function ApiReferencePage() {
  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let cancelled = false
    import('rapidoc')
      .then(() => !cancelled && setReady(true))
      .catch(() => !cancelled && setFailed(true))
    return () => {
      cancelled = true
    }
  }, [])

  // Live theme subscription: RapiDoc reads its theme attrs once at mount, so
  // the element is keyed on the resolved theme to force a re-mount on switch.
  const dark = useResolvedTheme() === 'dark'

  return (
    <div className="pb-8">
      <Seo
        title="API Reference"
        description="The full Pradra Studio REST API, generated from OpenAPI. Base path /api/v1; authenticate with a Bearer JWT or an API token."
        path="/docs/api"
        type="article"
      />
      <h1 className="text-heading-2">API Reference</h1>
      <p className="text-muted-foreground mt-1 mb-4 text-sm">
        The full REST API, generated from <code>openapi/aiforge.yaml</code>. Base path{' '}
        <code>/api/v1</code>; authenticate with a Bearer JWT or an API token.
      </p>
      {failed ? (
        <div role="alert" className="text-destructive text-sm">
          Could not load the API reference viewer. The raw spec is at{' '}
          <a href="/openapi/aiforge.yaml" className="text-primary hover:underline">
            /openapi/aiforge.yaml
          </a>
          .
        </div>
      ) : !ready ? (
        <p className="text-muted-foreground text-sm">Loading API reference…</p>
      ) : (
        createElement('rapi-doc', {
          key: dark ? 'dark' : 'light',
          'spec-url': '/openapi/aiforge.yaml',
          'render-style': 'read',
          'show-header': 'false',
          'allow-authentication': 'true',
          'allow-server-selection': 'false',
          'allow-try': 'true',
          theme: dark ? 'dark' : 'light',
          'bg-color': dark ? '#0a0a0a' : '#ffffff',
          'text-color': dark ? '#ededed' : '#18181b',
          'primary-color': dark ? '#52a9ff' : '#0070f3',
          'font-size': 'largest',
          style: { width: '100%', height: '78vh', border: '1px solid var(--border)', borderRadius: 'var(--radius)' },
        })
      )}
    </div>
  )
}
