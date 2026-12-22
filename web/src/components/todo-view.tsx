import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ChevronRightIcon, FileTextIcon, FolderIcon, InboxIcon, PlusIcon, WorkflowIcon } from "lucide-react"
import { cn } from "cn"

import { AddProject } from "@/components/add-project"
import { Capsule, Group, KindTile, LargeTitle, Title } from "@/components/kit"
import { CancelButton, StateChip } from "@/components/request-parts"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DocKind, InteractionState, type DocSummary } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { ProjectContext, scopedKey, useAllRequests, usePending, useProjects, useRespond, useStatuses, type Scoped } from "@/lib/queries"
import { kindLabels, kindName } from "@/lib/rpc"
import { clock, duration, useNow } from "@/lib/time"
import { fade, reviewCount } from "@/lib/ui"

/** TodoView 是全部项目的待办: 等待回应的请求在前, 其后是各项目中有待核对内容的文档, 最近结束的请求默认收起. */
export function TodoView() {
  const all = useAllRequests().data
  const projects = useProjects().data
  const pending = usePending()
  const statuses = useStatuses(projects ?? [])
  const now = useNow()
  const [showClosed, setShowClosed] = useState(false)
  const [adding, setAdding] = useState(false)

  if (!all || !projects || statuses.some((s) => s.isPending && s.fetchStatus !== "idle")) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-8 w-24" />
        <Skeleton className="mt-5 h-32 rounded-2xl" />
      </div>
    )
  }
  const reviews = projects.flatMap((project, i) => {
    const docs = statuses[i]?.data?.docs.filter((d) => reviewCount(d) > 0) ?? []
    return docs.length > 0 ? [{ project, docs }] : []
  })
  const closed = all
    .filter((s) => s.request.state !== InteractionState.PENDING)
    .sort((a, b) => Number(b.request.closedAt - a.request.closedAt))
    .slice(0, 8)

  return (
    <div className="flex flex-col">
      <LargeTitle title="待办" />
      <AnimatePresence initial={false} mode="popLayout">
        {projects.length === 0 ? (
          <motion.div key="none" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
            <FolderIcon className="size-10 text-tertiary" strokeWidth={1.4} />
            <p className="text-[15px]">暂无项目</p>
            <Button variant="tinted" className="mt-1" onClick={() => setAdding(true)}>
              <PlusIcon strokeWidth={2.4} />
              添加项目…
            </Button>
          </motion.div>
        ) : pending.length + reviews.length === 0 ? (
          <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
            <InboxIcon className="size-10 text-tertiary" strokeWidth={1.4} />
            <p className="text-[15px]">暂无待办</p>
          </motion.div>
        ) : (
          <motion.div key="list" {...fade} className="mt-5 flex flex-col gap-6">
            <AnimatePresence initial={false}>
              {pending.length > 0 && (
                <motion.div key="waiting" layout="position" {...fade}>
                  <Group header={<span className="font-semibold text-foreground">等待回应</span>}>
                    <AnimatePresence initial={false}>
                      {pending.map((it) => (
                        <RequestRow key={scopedKey(it)} item={it} trailing={duration(now - Number(it.request.createdAt))} />
                      ))}
                    </AnimatePresence>
                  </Group>
                </motion.div>
              )}
              {reviews.map(({ project, docs }) => (
                <motion.div key={project.id} layout="position" {...fade}>
                  <Group
                    header={
                      <>
                        <span className="max-w-[60%] truncate font-semibold text-foreground">{project.name}</span>
                        <span className="h-3 w-px shrink-0 self-center bg-border" />
                        <span className="shrink-0 font-medium">待核对</span>
                      </>
                    }
                  >
                    {docs.map((d) => (
                      <DocRow key={d.id} project={project.id} doc={d} />
                    ))}
                  </Group>
                </motion.div>
              ))}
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
                    <RequestRow key={scopedKey(it)} item={it} trailing={clock(Number(it.request.closedAt))} closed />
                  ))}
                </Group>
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      )}
      <AddProject open={adding} onOpenChange={setAdding} />
    </div>
  )
}

/** DocRow 是一篇有待核对内容的文档. */
function DocRow({ project, doc: d }: { project: string; doc: DocSummary }) {
  const { go } = useNav()
  const Icon = d.kind === DocKind.FLOW ? WorkflowIcon : FileTextIcon
  return (
    <button
      type="button"
      onClick={() => go({ view: "doc", project, kind: kindName(d.kind), id: d.id })}
      className="group/row flex h-11 w-full cursor-default items-center gap-3 pl-4 text-left outline-none transition-colors duration-150 hover:bg-fill focus-visible:bg-fill active:bg-muted"
    >
      <Icon className="size-[17px] shrink-0 text-primary" />
      <span className="flex h-full min-w-0 flex-1 items-center gap-2 pr-2.5 shadow-[inset_0_-0.5px_0_var(--border)] group-last/row:shadow-none">
        <span className="min-w-0 flex-1 truncate text-[15px]">{d.title || d.id}</span>
        <Capsule tone="pending">{reviewCount(d)} 处待核对</Capsule>
        <ChevronRightIcon className="size-4 shrink-0 text-tertiary" strokeWidth={2.4} />
      </span>
    </button>
  )
}

function Cancel({ id }: { id: string }) {
  const respond = useRespond()
  return (
    <CancelButton
      className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100"
      disabled={respond.isPending}
      onConfirm={() => respond.mutate({ id, cancel: true })}
    />
  )
}

/** RequestRow 是一条请求: 类型图标、标题, 以及所属项目与发起的会话; 右侧为时间, 等待中的请求悬停时可取消. */
function RequestRow({ item, trailing, closed }: { item: Scoped; trailing: string; closed?: boolean }) {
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
            <span className={cn("truncate text-[15px] leading-5", closed && "text-muted-foreground")}>
              <Title text={r.title} />
            </span>
            <span className="flex min-w-0 items-center gap-2 text-[13px] leading-[18px] text-muted-foreground">
              <span className="shrink-0">{kindLabels[r.kind]}</span>
              <span className="h-3 w-px shrink-0 bg-border" />
              <span className="shrink-0">{project.name}</span>
              <span className="h-3 w-px shrink-0 bg-border" />
              <span className="shrink-0">{r.session?.client || "未知宿主"}</span>
              <span className="truncate font-mono text-[12px]">{r.session?.id}</span>
            </span>
          </div>
          {closed ? (
            <StateChip request={r} />
          ) : (
            <ProjectContext value={project.id}>
              <Cancel id={r.id} />
            </ProjectContext>
          )}
          <span className="shrink-0 text-[13px] text-muted-foreground tabular-nums">{trailing}</span>
          <ChevronRightIcon className="size-4 shrink-0 text-tertiary" strokeWidth={2.4} />
        </div>
      </div>
    </motion.div>
  )
}
