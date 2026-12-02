import * as React from "react"
import { cn } from "cn"

function Textarea({ className, ...props }: React.ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        "flex field-sizing-content min-h-10 w-full resize-none rounded-xl bg-fill px-3.5 py-2.5 text-[15px] leading-snug transition-[background-color,box-shadow] duration-150 outline-none placeholder:text-tertiary focus-visible:bg-card focus-visible:ring-[3px] focus-visible:ring-ring/35 disabled:cursor-not-allowed disabled:opacity-50",
        className,
      )}
      {...props}
    />
  )
}

export { Textarea }
