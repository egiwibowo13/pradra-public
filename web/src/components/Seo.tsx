import { SITE_NAME, DEFAULT_OG_IMAGE, absoluteUrl, SITE_URL } from '@/lib/seo'

// Per-route <head> metadata. Relies on React 19's native hoisting of <title>,
// <meta>, and <link> — whatever these components render is lifted into
// <head>, so no react-helmet dependency is needed. Mount ONE <Seo> (or
// <NoIndex>) per rendered route; the app subtree (AppLayout) and the public
// subtree (landing/docs) never mount both at once, so robots directives don't
// collide.
//
// JSON-LD is emitted as an inline <script type="application/ld+json"> — valid
// anywhere in the document and picked up by Google + AI answer engines.

export interface SeoProps {
  title: string
  description: string
  /** Route path for canonical + og:url, e.g. "/docs/quickstart". */
  path: string
  /** og:type — "website" for the landing page, "article" for docs. */
  type?: 'website' | 'article'
  image?: string
  /** When true, ask crawlers not to index this route. */
  noindex?: boolean
  /** Structured data objects; serialized into one JSON-LD block. */
  jsonLd?: Record<string, unknown> | Record<string, unknown>[]
  /** Comma-joined into <meta name="keywords">; EN + ID phrases. */
  keywords?: string[]
  /**
   * The page serves the same URL to English and Indonesian readers, so it
   * declares self-referential hreflang alternates (en + id + x-default) —
   * this tells Google the one URL is valid for both languages instead of
   * looking like a missing localized version.
   */
  bilingual?: boolean
}

export function Seo({
  title,
  description,
  path,
  type = 'website',
  image = DEFAULT_OG_IMAGE,
  noindex = false,
  jsonLd,
  keywords,
  bilingual = false,
}: SeoProps) {
  // Title shown in the browser tab and SERP. The landing page owns the bare
  // brand; every other page is suffixed for context.
  const fullTitle = title === SITE_NAME ? title : `${title} · ${SITE_NAME}`
  const canonical = absoluteUrl(path)
  const imageUrl = image.startsWith('http') ? image : `${SITE_URL}${image}`
  const blocks = jsonLd ? (Array.isArray(jsonLd) ? jsonLd : [jsonLd]) : []

  return (
    <>
      <title>{fullTitle}</title>
      <meta name="description" content={description} />
      {keywords && keywords.length > 0 ? (
        <meta name="keywords" content={keywords.join(', ')} />
      ) : null}
      <link rel="canonical" href={canonical} />
      <meta
        name="robots"
        content={noindex ? 'noindex, nofollow' : 'index, follow, max-image-preview:large'}
      />

      {/* Same URL is valid for English and Indonesian readers. */}
      {bilingual ? (
        <>
          <link rel="alternate" hrefLang="en" href={canonical} />
          <link rel="alternate" hrefLang="id" href={canonical} />
          <link rel="alternate" hrefLang="x-default" href={canonical} />
        </>
      ) : null}

      {/* Open Graph */}
      <meta property="og:site_name" content={SITE_NAME} />
      <meta property="og:type" content={type} />
      <meta property="og:title" content={fullTitle} />
      <meta property="og:description" content={description} />
      <meta property="og:url" content={canonical} />
      <meta property="og:image" content={imageUrl} />
      <meta property="og:locale" content="en_US" />
      {bilingual ? <meta property="og:locale:alternate" content="id_ID" /> : null}

      {/* Twitter / X */}
      <meta name="twitter:card" content="summary_large_image" />
      <meta name="twitter:title" content={fullTitle} />
      <meta name="twitter:description" content={description} />
      <meta name="twitter:image" content={imageUrl} />

      {blocks.map((block, i) => (
        <script
          key={i}
          type="application/ld+json"
          dangerouslySetInnerHTML={{ __html: JSON.stringify(block) }}
        />
      ))}
    </>
  )
}

// Shorthand for private/auth/utility routes: emit only a noindex directive and
// a canonical, nothing else. Mount once at the top of the route (or, for the
// whole app, in AppLayout).
export function NoIndex({ path }: { path?: string }) {
  return (
    <>
      {/* index.html declares no <title>; give private pages a stable tab title
          here so there is exactly one, React-owned <title> per route. */}
      <title>{SITE_NAME}</title>
      <meta name="robots" content="noindex, nofollow" />
      {path ? <link rel="canonical" href={absoluteUrl(path)} /> : null}
    </>
  )
}
