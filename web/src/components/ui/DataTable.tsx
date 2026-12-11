import type { ReactNode } from 'react'

export interface Column<T> {
  key: string
  header: string
  className?: string
  render: (row: T) => ReactNode
}

interface DataTableProps<T> {
  columns: Column<T>[]
  rows: T[] | undefined
  rowKey: (row: T) => string
  onRowClick?: (row: T) => void
  isLoading?: boolean
  isError?: boolean
  emptyTitle: string
  emptyDescription?: string
}

export function DataTable<T>({
  columns,
  rows,
  rowKey,
  onRowClick,
  isLoading,
  isError,
  emptyTitle,
  emptyDescription,
}: DataTableProps<T>) {
  return (
    <div className="border-border bg-card overflow-x-auto rounded-lg border">
      {isLoading ? (
        <p className="text-muted-foreground p-4 text-sm">Loading…</p>
      ) : isError ? (
        <div role="alert" className="text-destructive p-4 text-sm">
          Failed to load data.
        </div>
      ) : !rows || rows.length === 0 ? (
        <div className="p-10 text-center">
          <p className="text-sm font-medium">{emptyTitle}</p>
          {emptyDescription ? (
            <p className="text-muted-foreground mt-1 text-sm">{emptyDescription}</p>
          ) : null}
        </div>
      ) : (
        <table className="w-full text-sm tabular-nums">
          <thead>
            <tr className="border-border text-muted-foreground border-b text-left text-xs">
              {columns.map((c) => (
                <th key={c.key} className={`px-3 py-2 font-medium ${c.className ?? ''}`}>
                  {c.header}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr
                key={rowKey(row)}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                className={`border-border/60 border-b last:border-0 ${
                  onRowClick ? 'hover:bg-muted/60 cursor-pointer' : ''
                }`}
              >
                {columns.map((c) => (
                  <td key={c.key} className={`px-3 py-2.5 ${c.className ?? ''}`}>
                    {c.render(row)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
