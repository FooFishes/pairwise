import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ChevronRightIcon, InboxIcon } from "lucide-react"
import { cn } from "cn"

import { Group, KindTile, LargeTitle } from "@/components/kit"
import { CancelButton, StateChip } from "@/components/request-parts"
import { Skeleton } from "@/components/ui/skeleton"
import { InteractionState, type Interaction } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useRequests } from "@/lib/queries"
import { kindLabels } from "@/lib/rpc"
import { clock, duration, useNow } from "@/lib/time"
import { fade } from "@/lib/ui"

/** groupBySession 按发起会话分组, 组内与组间都按发起时间先后排列. */
function groupBySession(list: Interaction[]) {
  const groups = new Map<string, Interaction[]>()
  for (const r of [...list].reverse()) {
    const key = `${r.session?.client}\u0000${r.session?.id}`
    groups.set(key, [...(groups.get(key) ?? []), r])
  }
  return [...groups.values()]
}

/** WaitingView 是等待列表: 按会话分组列出等待回应的请求, 最近结束的请求默认收起. */
export function WaitingView() {
  const q = useRequests()
  const now = useNow()
  const [showClosed, setShowClosed] = useState(false)

  if (q.isPending) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-8 w-36" />
        <Skeleton className="mt-5 h-32 rounded-2xl" />
      </div>
    )
  }
  const all = q.data ?? []
  const pending = all.filter((r) => r.state === InteractionState.PENDING)
  const closed = all.filter((r) => r.state !== InteractionState.PENDING).slice(0, 8)

  return (
    <div className="flex flex-col">
      <LargeTitle title="等待回应" />
      <AnimatePresence initial={false} mode="popLayout">
        {pending.length === 0 ? (
          <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
            <InboxIcon className="size-10 text-tertiary" strokeWidth={1.4} />
            <p className="text-[15px]">没有等待中的请求</p>
          </motion.div>
        ) : (
          <motion.div key="list" {...fade} className="mt-5 flex flex-col gap-6">
            <AnimatePresence initial={false}>
              {groupBySession(pending).map((list) => {
                const s = list[0].session
                return (
                  <motion.div key={`${s?.client}/${s?.id}`} layout="position" {...fade}>
                    <Group
                      header={
                        <>
                          <span className="shrink-0 font-medium">{s?.client || "未知宿主"}</span>
                          <span className="truncate font-mono text-[12px]">{s?.id || "未命名会话"}</span>
                        </>
                      }
                    >
                      <AnimatePresence initial={false}>
                        {list.map((r) => (
                          <Row key={r.id} request={r} trailing={duration(now - Number(r.createdAt))} />
                        ))}
                      </AnimatePresence>
                    </Group>
                  </motion.div>
                )
              })}
            </AnimatePresence>
          </motion.div>
        )}
      </AnimatePresence>

      {closed.length > 0 && (
        <div className="mt-8 flex flex-col gap-1.5">
          <button
            type="button"
            aria-expanded={showClosed}
            onClick={() => setShowClosed((v) => !v)}
            className="flex w-fit items-center gap-0.5 px-4 text-[13px] text-muted-foreground transition-colors hover:text-foreground"
          >
            最近结束
            <ChevronRightIcon className={cn("size-3.5 transition-transform duration-200", showClosed && "rotate-90")} strokeWidth={2.4} />
          </button>
          <AnimatePresence initial={false}>
            {showClosed && (
              <motion.div
                initial={{ height: 0, opacity: 0 }}
                animate={{ height: "auto", opacity: 1 }}
                exit={{ height: 0, opacity: 0 }}
                className="overflow-hidden"
              >
                <Group>
                  {closed.map((r) => (
                    <Row key={r.id} request={r} trailing={clock(Number(r.closedAt))} closed />
                  ))}
                </Group>
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      )}
    </div>
  )
}

/** Row 是分组列表中的一行: 类型图标、标题与副标题, 右侧为时间与指示箭头, 等待中的请求悬停时可取消. */
function Row({ request: r, trailing, closed }: { request: Interaction; trailing: string; closed?: boolean }) {
  const { go } = useNav()
  return (
    <motion.div
      layout="position"
      initial={{ opacity: 0, height: 0 }}
      animate={{ opacity: 1, height: "auto" }}
      exit={{ opacity: 0, height: 0 }}
      className="group/row overflow-hidden"
    >
      <div
        role="link"
        tabIndex={0}
        onClick={() => go({ view: "request", id: r.id })}
        onKeyDown={(e) => {
          if (e.key === "Enter") go({ view: "request", id: r.id })
        }}
        className="flex cursor-default items-center gap-3 pl-4 outline-none transition-colors duration-150 hover:bg-fill focus-visible:bg-fill active:bg-muted"
      >
        <KindTile kind={r.kind} className={cn(closed && "opacity-55")} />
        <div className="flex min-h-[58px] min-w-0 flex-1 items-center gap-2 py-2 pr-2.5 shadow-[inset_0_-0.5px_0_var(--border)] group-last/row:shadow-none">
          <div className="flex min-w-0 flex-1 flex-col">
            <span className={cn("truncate text-[15px] leading-5", closed && "text-muted-foreground")}>{r.title}</span>
            <span className="text-[13px] leading-[18px] text-muted-foreground">{kindLabels[r.kind]}</span>
          </div>
          {closed ? (
            <StateChip request={r} />
          ) : (
            <CancelButton id={r.id} className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100" />
          )}
          <span className="shrink-0 text-[13px] text-muted-foreground tabular-nums">{trailing}</span>
          <ChevronRightIcon className="size-4 shrink-0 text-tertiary" strokeWidth={2.4} />
        </div>
      </div>
    </motion.div>
  )
}
