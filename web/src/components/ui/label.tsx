import * as React from "react"
import { Label as LabelPrimitive } from "radix-ui"

import { cn } from "@/lib/utils"

function Label({
  className,
  ...props
}: React.ComponentProps<typeof LabelPrimitive.Root>) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      className={cn(
        // leading-5 (not shadcn's leading-none) on purpose: the plain-<label>
        // pages get 20px line boxes from text-sm, so a 14px line box here would
        // render this Label 3px tighter to its control than an identical field
        // one page over. Same line box + same mb-2 = the same 8px gap everywhere.
        "mb-2 flex items-center gap-2 text-sm leading-5 font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
        className
      )}
      {...props}
    />
  )
}

export { Label }
