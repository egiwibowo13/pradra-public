import horizontalUrl from '../assets/brand/pradra-studio-logo-horizontal.svg'
import iconUrl from '../assets/brand/pradra-studio-icon.svg'
import stackedUrl from '../assets/brand/pradra-studio-logo-primary.svg'

// The Pradra Studio brand mark. Three provided variants:
//  - horizontal: icon + "Pradra Studio" wordmark on one line (headers/topbar)
//  - stacked:    icon over a centered wordmark (auth screens, hero spots)
//  - icon:       just the stacked-squares glyph, no text (favicons, tight spots)
//
// The wordmark variants carry dark text baked into the SVG, so they only read
// on light surfaces — never place them on a themed background (the app has a
// dark theme). Prefer `Wordmark` below, or the text-free `icon` variant,
// both of which are safe on any background.
type Variant = 'horizontal' | 'stacked' | 'icon'

const SRC: Record<Variant, string> = {
  horizontal: horizontalUrl,
  stacked: stackedUrl,
  icon: iconUrl,
}

export function Logo({
  variant = 'horizontal',
  className,
  alt = 'Pradra Studio',
}: {
  variant?: Variant
  className?: string
  alt?: string
}) {
  // Decorative when it sits next to a text label; otherwise the alt names it.
  return <img src={SRC[variant]} alt={alt} className={className} draggable={false} />
}

// Brand lockup built from the icon glyph + live HTML text, so the wordmark's
// size, weight, and colour are ours to control (and theme-aware via tokens) —
// unlike the baked-in text of the horizontal/primary SVGs, which renders small
// and fixed. Prefer this in headers where the wordmark should be legible.
export function Wordmark({
  className,
  iconClassName = 'h-7 w-7',
  textClassName = 'text-lg',
}: {
  className?: string
  iconClassName?: string
  textClassName?: string
}) {
  return (
    <span className={`flex items-center gap-2 ${className ?? ''}`}>
      <Logo variant="icon" className={iconClassName} alt="" />
      <span className={`tracking-tight ${textClassName}`}>
        <span className="text-foreground font-semibold">Pradra</span>{' '}
        <span className="text-muted-foreground font-normal">Studio</span>
      </span>
    </span>
  )
}
