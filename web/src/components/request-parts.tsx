import type { ReactNode } from "react"
import { motion } from "motion/react"
import { cn } from "cn"

import { ArmedButton, Capsule } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { InteractionState, type Interaction } from "@/gen/pair/v1/pair_pb"
import { useRespond } from "@/lib/queries"
import { stateLabel } from "@/lib/rpc"

/** StateChip 标出已结束请求的结论. */
export function StateChip({ request: r }: { request: Interaction }) {
  return <Capsule tone={r.state === InteractionState.CANCELLED ? "gray" : "confirmed"}>{stateLabel(r)}</Capsule>
}

/** Meta 是一组并列的元信息: 标签淡、值深, 项与项之间用细竖线分隔. */
export function Meta({ items, className }: { items: [string, string][]; className?: string }) {
  return (
    <dl className={cn("flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px]", className)}>
      {items.map(([label, value], i) => (
        <div key={label} className="flex min-w-0 items-center gap-3">
          {i > 0 && <span className="h-3 w-px bg-border" />}
          <div className="flex min-w-0 items-baseline gap-1.5">
            <dt className="shrink-0 text-muted-foreground">{label}</dt>
            <dd className="truncate tabular-nums">{value}</dd>
          </div>
        </div>
      ))}
    </dl>
  )
}

/** CancelButton 取消等待中的请求. */
export function CancelButton({ id, className }: { id: string; className?: string }) {
  const respond = useRespond()
  return (
    <ArmedButton
      idle="取消请求"
      armed="确认取消"
      disabled={respond.isPending}
      className={className}
      onConfirm={() => respond.mutate({ id, cancel: true })}
    />
  )
}

/** Footer 是吸附在视口底部的材质底栏, 承载回应输入与提交按钮. */
export function Footer({ children }: { children: ReactNode }) {
  return (
    <motion.div
      initial={{ opacity: 0, y: 12 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: 12 }}
      transition={{ duration: 0.22, ease: [0.25, 0.1, 0.25, 1] }}
      className="material hairline-t bleed sticky bottom-0 z-10 mt-auto pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]"
    >
      {children}
    </motion.div>
  )
}

/** Submit 是底栏的主按钮, count 是随这次提交生效的数量, 为 0 时不显示. */
export function Submit({ label, count = 0, disabled, onClick }: { label: string; count?: number; disabled: boolean; onClick: () => void }) {
  return (
    <>
      <Kbd className="ml-auto hidden sm:inline-flex">⌘↩</Kbd>
      <Button size="lg" className="min-w-0 max-sm:ml-auto max-sm:px-3.5" disabled={disabled} onClick={onClick}>
        <span className="truncate">{label}</span>
        {count > 0 && (
          <span className="-mr-1.5 min-w-5 rounded-full bg-primary-foreground/22 px-1.5 text-center text-[12px] leading-5 font-semibold tabular-nums">
            {count}
          </span>
        )}
      </Button>
    </>
  )
}
