import { useRef, useState, type ReactNode } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import { Link } from 'react-router-dom'
import rehypeAutolinkHeadings from 'rehype-autolink-headings'
import rehypeHighlight from 'rehype-highlight'
import rehypeSlug from 'rehype-slug'
import remarkGfm from 'remark-gfm'
import { getDoc } from '../../features/docs/manifest'
import { Mermaid } from './Mermaid'
import './docs.css'

function CopyButton({ getText }: { getText: () => string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button
      type="button"
      className="docs-copy"
      onClick={() => {
        void navigator.clipboard?.writeText(getText())
        setCopied(true)
        setTimeout(() => setCopied(false), 1200)
      }}
    >
      {copied ? 'Copied' : 'Copy'}
    </button>
  )
}

// A fenced block: mermaid renders as a diagram; everything else is a scrollable,
// copyable code box. rehype-highlight is told to leave `mermaid` as plain text
// (see rehypePlugins below), so the diagram source arrives intact.
function CodeBlock({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLPreElement>(null)
  const el = children as { props?: { className?: string; children?: ReactNode } }
  const className = el?.props?.className ?? ''
  const rawText = String(el?.props?.children ?? '')

  if (className.includes('language-mermaid')) {
    return <Mermaid chart={rawText.trim()} />
  }
  return (
    <div className="docs-code">
      <CopyButton getText={() => ref.current?.innerText ?? rawText} />
      <pre ref={ref}>{children}</pre>
    </div>
  )
}

// Rewrites in-doc links: `05-ai-solution.md` (or ./…, docs/…) becomes an
// in-app route to that doc; #anchors stay on the page; http(s) opens in a new
// tab. A .md link that points at a doc the portal does not bundle falls through
// to a plain anchor rather than a dead in-app route.
function DocLink({ href, children }: { href?: string; children: ReactNode }) {
  if (!href) return <>{children}</>
  if (href.startsWith('#')) return <a href={href}>{children}</a>
  if (/^https?:\/\//.test(href)) {
    return (
      <a href={href} target="_blank" rel="noopener noreferrer">
        {children}
      </a>
    )
  }
  const mdMatch = href.match(/([^/]+)\.md(#.*)?$/)
  if (mdMatch && getDoc(mdMatch[1])) {
    return <Link to={`/docs/${mdMatch[1]}${mdMatch[2] ?? ''}`}>{children}</Link>
  }
  // In-app absolute links (e.g. /docs/getting-started, /docs/api) route through
  // the SPA rather than triggering a full page reload.
  if (href.startsWith('/')) return <Link to={href}>{children}</Link>
  return <a href={href}>{children}</a>
}

const components: Components = {
  pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
  a: ({ href, children }) => <DocLink href={href}>{children}</DocLink>,
  table: ({ children }) => (
    <div className="docs-table-wrap">
      <table>{children}</table>
    </div>
  ),
}

export function Markdown({ content }: { content: string }) {
  return (
    <div className="docs-prose">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[
          rehypeSlug,
          [rehypeAutolinkHeadings, { behavior: 'wrap' }],
          [rehypeHighlight, { detect: true, ignoreMissing: true, plainText: ['mermaid'] }],
        ]}
        components={components}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
