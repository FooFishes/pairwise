import { useEffect, useId, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { EyeIcon, SignpostIcon } from "lucide-react"
import { cn } from "cn"

import { Button } from "@/components/ui/button"
import { InteractionKind } from "@/gen/pair/v1/pair_pb"

const ease = [0.25, 0.1, 0.25, 1] as const

/** Collapse 展开与收起内容: 高度与透明度一起过渡, 下方的内容随之平移. */
export function Collapse({ open, children, ...props }: { open: boolean; children: ReactNode; "data-sidebar-children"?: boolean }) {
  return (
    <AnimatePresence initial={false}>
      {open && (
        <motion.div
          {...props}
          initial={{ height: 0, opacity: 0 }}
          animate={{ height: "auto", opacity: 1 }}
          exit={{ height: 0, opacity: 0 }}
          transition={{ duration: 0.22, ease }}
          className="overflow-hidden"
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  )
}

/** Count 是会变化的数量: 增加时新数字自下而上滚入, 减少时自上而下. */
export function Count({ value }: { value: number }) {
  const [last, setLast] = useState({ value, up: true })
  if (last.value !== value) setLast({ value, up: value > last.value })
  const from = (up: boolean) => ({ y: up ? "70%" : "-70%", opacity: 0 })
  return (
    <span className="relative inline-flex overflow-y-clip tabular-nums">
      <AnimatePresence mode="popLayout" initial={false} custom={last.up}>
        <motion.span
          key={value}
          custom={last.up}
          variants={{ enter: from, rest: { y: 0, opacity: 1 }, leave: (up: boolean) => from(!up) }}
          initial="enter"
          animate="rest"
          exit="leave"
        >
          {value}
        </motion.span>
      </AnimatePresence>
    </span>
  )
}

/** Segmented 是 Apple 风格的分段控件: 填充色轨道上滑动的浮起滑块; 左右方向键切换. */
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
    <div
      role="tablist"
      onKeyDown={(e) => {
        const step = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0
        const next = step && items[items.findIndex((it) => it.value === value) + step]
        if (!next) return
        e.preventDefault()
        onChange(next.value)
        ;(e.currentTarget.children[items.indexOf(next)] as HTMLElement).focus()
      }}
      className={cn("inline-flex h-8 shrink-0 rounded-[9px] bg-muted p-[2px]", className)}
    >
      {items.map((it) => {
        const on = it.value === value
        return (
          <button
            key={it.value}
            type="button"
            role="tab"
            aria-selected={on}
            tabIndex={on ? 0 : -1}
            onClick={() => onChange(it.value)}
            className={cn(
              "group/seg relative flex min-w-14 flex-1 items-center justify-center gap-1 rounded-[7px] px-3 text-[13px] whitespace-nowrap transition-colors duration-200 outline-none focus-visible:ring-2 focus-visible:ring-ring/40",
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
            <span className="relative transition-transform duration-150 group-active/seg:scale-[0.96]">{it.label}</span>
            {it.count !== undefined && <span className="relative text-muted-foreground"><Count value={it.count} /></span>}
          </button>
        )
      })}
    </div>
  )
}

/** Title 是标题文字, 其中反引号包住的部分显示为代码. */
export function Title({ text }: { text: string }) {
  return text.split(/`([^`]+)`/).map((s, i) =>
    i % 2 === 1 ? (
      <code key={i} className="rounded-[5px] bg-fill px-1 py-px font-mono text-[0.87em]">
        {s}
      </code>
    ) : (
      s
    ),
  )
}

/** LargeTitle 是视图顶部的大标题与副标题. */
export function LargeTitle({ title, subtitle, eyebrow }: { title: ReactNode; subtitle?: ReactNode; eyebrow?: ReactNode }) {
  return (
    <header className="flex flex-col gap-1">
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
export function Capsule({ tone, children }: { tone: "pending" | "confirmed" | "gray"; children: ReactNode }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 shrink-0 items-center rounded-full px-2 text-[12px] font-semibold",
        tone === "pending" && "bg-pending/14 text-pending",
        tone === "confirmed" && "bg-confirmed/14 text-confirmed",
        tone === "gray" && "bg-fill text-muted-foreground",
      )}
    >
      {children}
    </span>
  )
}

/** ArmedButton 是需要二次确认的破坏性操作: 先点一下变为确认态, 三秒内再点才执行; 底色随剩余的时间缩短. */
export function ArmedButton({
  idle,
  armed: armedLabel,
  onConfirm,
  disabled,
  className,
}: {
  idle: string
  armed: string
  onConfirm: () => void
  disabled?: boolean
  className?: string
}) {
  const [armed, setArmed] = useState(false)
  useEffect(() => {
    if (!armed) return
    const t = setTimeout(() => setArmed(false), 3000)
    return () => clearTimeout(t)
  }, [armed])
  return (
    <Button
      variant={armed ? "destructive" : "gray"}
      size="sm"
      disabled={disabled}
      className={cn("relative overflow-hidden rounded-full px-3 transition-[color,background-color,opacity]", !armed && "text-muted-foreground", className, armed && "opacity-100!")}
      onClick={(e) => {
        e.stopPropagation()
        if (armed) onConfirm()
        else setArmed(true)
      }}
      onKeyDown={(e) => e.stopPropagation()}
    >
      {armed && (
        <motion.span
          aria-hidden
          initial={{ scaleX: 1 }}
          animate={{ scaleX: 0 }}
          transition={{ duration: 3, ease: "linear" }}
          className="absolute inset-0 origin-left bg-destructive/15"
        />
      )}
      <AnimatePresence mode="wait" initial={false}>
        <motion.span
          className="relative"
          key={armed ? "armed" : "idle"}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.12 }}
        >
          {armed ? armedLabel : idle}
        </motion.span>
      </AnimatePresence>
    </Button>
  )
}

/** PathText 显示文件系统路径: 放不下时从开头截断, 保留更有辨识度的末段. */
export function PathText({ path, className }: { path: string; className?: string }) {
  return (
    <span dir="rtl" title={path} className={cn("block truncate text-left font-mono text-[12px] text-muted-foreground", className)}>
      <bdi>{path}</bdi>
    </span>
  )
}
