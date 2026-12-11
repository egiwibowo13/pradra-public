import * as Toast from '@radix-ui/react-toast'
import { useToastStore, type ToastItem } from '../../stores/toast'

// Neutral surface + a status dot: color never carries the message alone
// (the title does), and the semantic tokens keep both themes covered.
const dotStyles: Record<ToastItem['variant'], string> = {
  success: 'bg-success',
  error: 'bg-danger',
  info: 'bg-muted-foreground',
}

export function Toaster() {
  const toasts = useToastStore((s) => s.toasts)
  const dismiss = useToastStore((s) => s.dismiss)

  return (
    <Toast.Provider swipeDirection="right" duration={5000}>
      {toasts.map((t) => (
        <Toast.Root
          key={t.id}
          className="border-border bg-popover text-popover-foreground rounded-md border p-4 shadow-md"
          onOpenChange={(open) => {
            if (!open) dismiss(t.id)
          }}
        >
          <Toast.Title className="flex items-center gap-2 text-sm font-semibold">
            <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${dotStyles[t.variant]}`} />
            {t.title}
          </Toast.Title>
          {t.description ? (
            <Toast.Description className="text-muted-foreground mt-1 text-sm">
              {t.description}
            </Toast.Description>
          ) : null}
        </Toast.Root>
      ))}
      <Toast.Viewport className="fixed right-4 bottom-4 z-50 flex w-96 max-w-[calc(100vw-2rem)] flex-col gap-2" />
    </Toast.Provider>
  )
}
