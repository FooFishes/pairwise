import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

// 按钮沿用 Apple 的四种样式: 填充、着色、灰色与无底色, 另加破坏性着色.
const buttonVariants = cva(
  "inline-flex shrink-0 items-center justify-center font-medium whitespace-nowrap transition-[background-color,color,opacity,transform] duration-150 outline-none select-none focus-visible:ring-[3px] focus-visible:ring-ring/40 active:not-disabled:scale-[0.97] disabled:pointer-events-none disabled:opacity-40 [&_svg]:pointer-events-none [&_svg]:shrink-0",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground hover:bg-primary/90",
        tinted: "bg-primary/12 text-primary hover:bg-primary/18",
        gray: "bg-fill text-foreground hover:bg-muted",
        plain: "text-primary hover:bg-primary/8",
        ghost: "text-muted-foreground hover:bg-fill hover:text-foreground",
        destructive: "bg-destructive/12 text-destructive hover:bg-destructive/18",
      },
      size: {
        default: "h-8 gap-1.5 rounded-lg px-3 text-[13px] [&_svg:not([class*='size-'])]:size-4",
        sm: "h-7 gap-1 rounded-md px-2.5 text-[13px] [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-10 gap-1.5 rounded-xl px-4 text-[15px] font-semibold [&_svg:not([class*='size-'])]:size-4.5",
        icon: "size-8 rounded-lg [&_svg:not([class*='size-'])]:size-[17px]",
        "icon-sm": "size-7 rounded-md [&_svg:not([class*='size-'])]:size-4",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  },
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot.Root : "button"
  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
