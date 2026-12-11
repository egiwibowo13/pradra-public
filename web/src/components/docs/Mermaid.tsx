import { useEffect, useRef, useState } from 'react'
import { useResolvedTheme } from '../../stores/theme'

// Renders a mermaid diagram. mermaid is ~2MB, so it is imported lazily on first
// use — a docs page with no diagram never pays for it. Render failures show the
// diagram source rather than a blank box, so a typo in a `.md` is debuggable.
let mermaidPromise: Promise<typeof import('mermaid').default> | null = null

function loadMermaid() {
  mermaidPromise ??= import('mermaid').then((m) => m.default)
  return mermaidPromise
}

let seq = 0

export function Mermaid({ chart }: { chart: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [error, setError] = useState('')
  // Mermaid bakes colors into the rendered SVG, so a theme switch must
  // re-initialize and re-render — the resolved theme is an effect dep.
  const resolved = useResolvedTheme()

  useEffect(() => {
    let cancelled = false
    const id = `mermaid-${++seq}`
    loadMermaid()
      .then((mermaid) => {
        // `base` theme + explicit variables keeps diagrams on the app's own
        // palette (Inter, zinc surfaces, hairline borders) instead of
        // mermaid's stock look, in both themes.
        const dark = resolved === 'dark'
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: 'strict',
          theme: 'base',
          themeVariables: {
            fontFamily: "'Inter Variable', 'Inter', ui-sans-serif, sans-serif",
            fontSize: '13px',
            primaryColor: dark ? '#1c1c1f' : '#f4f4f5',
            primaryTextColor: dark ? '#ededed' : '#18181b',
            primaryBorderColor: dark ? '#333338' : '#d4d4d8',
            lineColor: dark ? '#52525b' : '#a1a1aa',
            secondaryColor: dark ? '#111111' : '#ffffff',
            tertiaryColor: dark ? '#171717' : '#fafafa',
            clusterBkg: dark ? '#111111' : '#fafafa',
            clusterBorder: dark ? '#27272a' : '#e4e4e7',
            edgeLabelBackground: dark ? '#0a0a0a' : '#ffffff',
            textColor: dark ? '#a1a1aa' : '#52525b',
            actorBkg: dark ? '#1c1c1f' : '#f4f4f5',
            actorBorder: dark ? '#333338' : '#d4d4d8',
            actorTextColor: dark ? '#ededed' : '#18181b',
            signalColor: dark ? '#a1a1aa' : '#52525b',
            signalTextColor: dark ? '#a1a1aa' : '#52525b',
            labelBoxBkgColor: dark ? '#171717' : '#fafafa',
            labelBoxBorderColor: dark ? '#27272a' : '#e4e4e7',
            noteBkgColor: dark ? '#171717' : '#fafafa',
            noteBorderColor: dark ? '#27272a' : '#e4e4e7',
            noteTextColor: dark ? '#a1a1aa' : '#52525b',
          },
          flowchart: { curve: 'basis', padding: 12, nodeSpacing: 40, rankSpacing: 48 },
        })
        return mermaid.render(id, chart)
      })
      .then(({ svg }) => {
        if (!cancelled && ref.current) ref.current.innerHTML = svg
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(e instanceof Error ? e.message : 'Failed to render diagram')
      })
    return () => {
      cancelled = true
    }
  }, [chart, resolved])

  if (error) {
    return (
      <pre className="docs-code" title={error}>
        <code>{chart}</code>
      </pre>
    )
  }
  return <div className="docs-mermaid" ref={ref} role="img" aria-label="diagram" />
}
