import { useId, type ReactNode } from "react"
import { motion } from "motion/react"
import { EyeIcon, SignpostIcon } from "lucide-react"
import { cn } from "cn"

import { InteractionKind } from "@/gen/pair/v1/pair_pb"

/** Segmented 是 Apple 风格的分段控件: 填充色轨道上滑动的浮起滑块. */
export function Segmented<T extends string>({
  value,
  onChange,
  items,
  className,
}: {
  value: T
  onChange: (v: T) => void
  items: { value: T; label: string; count?: number }[]
  className?: string
}) {
  const id = useId()
  return (
    <div role="tablist" className={cn("inline-flex h-8 shrink-0 rounded-[9px] bg-muted p-[2px]", className)}>
      {items.map((it) => {
        const on = it.value === value
        return (
          <button
            key={it.value}
            type="button"
            role="tab"
            aria-selected={on}
            onClick={() => onChange(it.value)}
            className={cn(
              "relative flex min-w-14 flex-1 items-center justify-center gap-1 rounded-[7px] px-3 text-[13px] whitespace-nowrap transition-colors duration-200 outline-none focus-visible:ring-2 focus-visible:ring-ring/40",
              on ? "font-semibold text-foreground" : "font-medium text-foreground/70 hover:text-foreground",
            )}
          >
            {on && (
              <motion.span
                layoutId={id}
                transition={{ type: "spring", bounce: 0.15, duration: 0.35 }}
                className="absolute inset-0 rounded-[7px] bg-card shadow-raised dark:bg-[#636366]"
              />
            )}
            <span className="relative">{it.label}</span>
            {it.count !== undefined && <span className="relative text-muted-foreground tabular-nums">{it.count}</span>}
          </button>
        )
      })}
    </div>
  )
}

/** LargeTitle 是视图顶部的大标题与副标题. */
export function LargeTitle({ title, subtitle, eyebrow }: { title: ReactNode; subtitle?: ReactNode; eyebrow?: ReactNode }) {
  return (
    <header className="flex flex-col gap-1 px-1">
      {eyebrow}
      <h1 className="text-[28px] leading-tight font-bold tracking-[-0.022em]">{title}</h1>
      {subtitle && <div className="text-[13px] text-muted-foreground">{subtitle}</div>}
    </header>
  )
}

/** Group 是 inset grouped 列表: 小标题加圆角卡片, 行间用缩进的发丝线分隔. */
export function Group({ header, children, className }: { header?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn("flex flex-col gap-1.5", className)}>
      {header && <div className="flex min-w-0 items-baseline gap-1.5 px-4 text-[13px] text-muted-foreground">{header}</div>}
      <div className="overflow-hidden rounded-2xl bg-card shadow-card">{children}</div>
    </section>
  )
}

const tiles = {
  [InteractionKind.ASK]: ["bg-primary", SignpostIcon],
  [InteractionKind.REVIEW]: ["bg-confirmed", EyeIcon],
} as const

/** KindTile 是请求类型的彩色图标方块, 拍板为蓝色路标, 过目为绿色眼睛. */
export function KindTile({ kind, size = 30, className }: { kind: InteractionKind; size?: number; className?: string }) {
  const [bg, Icon] = tiles[kind as keyof typeof tiles] ?? tiles[InteractionKind.ASK]
  return (
    <span
      style={{ width: size, height: size, borderRadius: size * 0.24 }}
      className={cn("inline-flex shrink-0 items-center justify-center text-white", bg, className)}
    >
      <Icon style={{ width: size * 0.56, height: size * 0.56 }} strokeWidth={2.2} />
    </span>
  )
}

/** Capsule 是状态胶囊. */
export function Capsule({ tone, children }: { tone: "pending" | "confirmed" | "gray" | "primary"; children: ReactNode }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 shrink-0 items-center rounded-full px-2 text-[12px] font-semibold",
        tone === "pending" && "bg-pending/14 text-pending",
        tone === "confirmed" && "bg-confirmed/14 text-confirmed",
        tone === "primary" && "bg-primary/12 text-primary",
        tone === "gray" && "bg-fill text-muted-foreground",
      )}
    >
      {children}
    </span>
  )
}
