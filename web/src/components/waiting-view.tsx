import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ChevronRightIcon, InboxIcon } from "lucide-react"
import { cn } from "cn"

import { Group, KindTile, LargeTitle } from "@/components/kit"
import { CancelButton, StateChip } from "@/components/request-parts"
import { Skeleton } from "@/components/ui/skeleton"
import { InteractionState } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { ProjectContext, scopedKey, useAllRequests, type Scoped } from "@/lib/queries"
import { kindLabels } from "@/lib/rpc"
import { clock, duration, useNow } from "@/lib/time"
import { fade } from "@/lib/ui"

/** groupBySession 按项目与发起会话分组, 组内与组间都按发起时间先后排列. */
function groupBySession(list: Scoped[]) {
  const groups = new Map<string, Scoped[]>()
  for (const s of [...list].reverse()) {
    const key = `${s.project.id}\u0000${s.request.session?.client}\u0000${s.request.session?.id}`
    groups.set(key, [...(groups.get(key) ?? []), s])
  }
  return [...groups]
}

/** WaitingView 是全部项目的等待列表: 按项目与会话分组列出等待回应的请求, 最近结束的请求默认收起. */
export function WaitingView() {
  const q = useAllRequests()
  const now = useNow()
  const [showClosed, setShowClosed] = useState(false)

  if (!q.data) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-8 w-36" />
        <Skeleton className="mt-5 h-32 rounded-2xl" />
      </div>
    )
  }
  const pending = q.data.filter((s) => s.request.state === InteractionState.PENDING)
  const closed = q.data
    .filter((s) => s.request.state !== InteractionState.PENDING)
    .sort((a, b) => Number(b.request.closedAt - a.request.closedAt))
    .slice(0, 8)

  return (
    <div className="flex flex-col">
      <LargeTitle title="等待回应" />
      <AnimatePresence initial={false} mode="popLayout">
        {pending.length === 0 ? (
          <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
            <InboxIcon className="size-10 text-tertiary" strokeWidth={1.4} />
            <p className="text-[15px]">暂无待回应请求</p>
          </motion.div>
        ) : (
          <motion.div key="list" {...fade} className="mt-5 flex flex-col gap-6">
            <AnimatePresence initial={false}>
              {groupBySession(pending).map(([key, list]) => {
                const { project, request } = list[0]
                const s = request.session
                return (
                  <motion.div key={key} layout="position" {...fade}>
                    <Group
                      header={
                        <>
                          <span className="max-w-[40%] shrink-0 truncate font-semibold text-foreground">{project.name}</span>
                          <span className="h-3 w-px shrink-0 self-center bg-border" />
                          <span className="shrink-0 font-medium">{s?.client || "未知宿主"}</span>
                          <span className="truncate font-mono text-[12px]">{s?.id || "未命名会话"}</span>
                        </>
                      }
                    >
                      <AnimatePresence initial={false}>
                        {list.map((it) => (
                          <Row key={it.request.id} item={it} trailing={duration(now - Number(it.request.createdAt))} />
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
                  {closed.map((it) => (
                    <Row key={scopedKey(it)} item={it} trailing={clock(Number(it.request.closedAt))} closed />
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

/** Row 是分组列表中的一行: 类型图标、标题与副标题, 右侧为时间与指示箭头, 等待中的请求悬停时可取消. 已结束的请求不分组, 副标题带所属项目. */
function Row({ item, trailing, closed }: { item: Scoped; trailing: string; closed?: boolean }) {
  const { go } = useNav()
  const { project, request: r } = item
  const open = () => go({ view: "request", project: project.id, id: r.id })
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
        onClick={open}
        onKeyDown={(e) => {
          if (e.key === "Enter") open()
        }}
        className="flex cursor-default items-center gap-3 pl-4 outline-none transition-colors duration-150 hover:bg-fill focus-visible:bg-fill active:bg-muted"
      >
        <KindTile kind={r.kind} className={cn(closed && "opacity-55")} />
        <div className="flex min-h-[58px] min-w-0 flex-1 items-center gap-2 py-2 pr-2.5 shadow-[inset_0_-0.5px_0_var(--border)] group-last/row:shadow-none">
          <div className="flex min-w-0 flex-1 flex-col">
            <span className={cn("truncate text-[15px] leading-5", closed && "text-muted-foreground")}>{r.title}</span>
            <span className="flex min-w-0 items-center gap-2 text-[13px] leading-[18px] text-muted-foreground">
              <span className="shrink-0">{kindLabels[r.kind]}</span>
              {closed && (
                <>
                  <span className="h-3 w-px shrink-0 bg-border" />
                  <span className="truncate">{project.name}</span>
                </>
              )}
            </span>
          </div>
          {closed ? (
            <StateChip request={r} />
          ) : (
            <ProjectContext value={project.id}>
              <CancelButton id={r.id} className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100" />
            </ProjectContext>
          )}
          <span className="shrink-0 text-[13px] text-muted-foreground tabular-nums">{trailing}</span>
          <ChevronRightIcon className="size-4 shrink-0 text-tertiary" strokeWidth={2.4} />
        </div>
      </div>
    </motion.div>
  )
}
