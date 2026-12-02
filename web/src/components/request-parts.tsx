import { useEffect, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { cn } from "cn"

import { Capsule } from "@/components/kit"
import { Button } from "@/components/ui/button"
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

/** CancelButton 取消等待中的请求, 先点一下变为确认态, 三秒内再点才执行. */
export function CancelButton({ id, className }: { id: string; className?: string }) {
  const respond = useRespond()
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
      disabled={respond.isPending}
      className={cn("rounded-full px-3 transition-[color,background-color,opacity]", !armed && "text-muted-foreground", className, armed && "opacity-100!")}
      onClick={(e) => {
        e.stopPropagation()
        if (armed) respond.mutate({ id, cancel: true })
        else setArmed(true)
      }}
    >
      <AnimatePresence mode="wait" initial={false}>
        <motion.span
          key={armed ? "armed" : "idle"}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.12 }}
        >
          {armed ? "确认取消" : "取消请求"}
        </motion.span>
      </AnimatePresence>
    </Button>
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
      className="material hairline-t sticky bottom-0 z-10 -mx-4 mt-auto px-4 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]"
    >
      {children}
    </motion.div>
  )
}
