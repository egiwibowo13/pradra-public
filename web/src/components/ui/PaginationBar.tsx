import type { components } from '../../api/schema'

type PageMeta = components['schemas']['Page']

interface PaginationBarProps {
  page: PageMeta | undefined
  onPageChange: (page: number) => void
}

export function PaginationBar({ page, onPageChange }: PaginationBarProps) {
  if (!page || page.total_pages <= 1) return null
  return (
    <div className="text-muted-foreground mt-3 flex items-center justify-between text-sm">
      <span className="tabular-nums">
        Page {page.number} of {page.total_pages} · {page.total_items} items
      </span>
      <div className="flex gap-1">
        <button
          type="button"
          disabled={page.number <= 1}
          onClick={() => onPageChange(page.number - 1)}
          className="hover:bg-accent hover:text-foreground rounded-md px-2.5 py-1 transition-colors disabled:pointer-events-none disabled:opacity-50"
        >
          Previous
        </button>
        <button
          type="button"
          disabled={page.number >= page.total_pages}
          onClick={() => onPageChange(page.number + 1)}
          className="hover:bg-accent hover:text-foreground rounded-md px-2.5 py-1 transition-colors disabled:pointer-events-none disabled:opacity-50"
        >
          Next
        </button>
      </div>
    </div>
  )
}
