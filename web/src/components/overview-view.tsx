import { useMemo, useState } from "react"
import { FileTextIcon, WorkflowIcon } from "lucide-react"
import { cn } from "cn"

import { Capsule, Group } from "@/components/kit"
import { NewDoc } from "@/components/new-doc"
import { ProjectTabs } from "@/components/project-tabs"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DocKind, type DocSummary, type SessionActivity } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useDocs, useProject, useSessions } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { duration, useNow } from "@/lib/time"
import { copy, reviewCount } from "@/lib/ui"

const none: SessionActivity[] = []

/** OverviewView 是项目总览: 正在工作的会话, 以及各篇文档与它们之间的引用关系. */
export function OverviewView() {
  const docs = useDocs()
  const { data: sessions = none } = useSessions()
  // 正在被会话写入的文档.
  const busy = useMemo(() => new Set(sessions.flatMap((s) => s.docs)), [sessions])
  return (
    <div className="flex flex-col">
      <ProjectTabs tab="project" />
      {sessions.length > 0 && (
        <Group header="正在工作的会话" className="mt-6">
          {sessions.map((s, i) => (
            <SessionRow key={i} activity={s} docs={docs.data ?? []} />
          ))}
        </Group>
      )}
      {docs.isPending ? (
        <Skeleton className="mt-6 h-44 rounded-2xl" />
      ) : docs.data?.length === 0 ? (
        <Empty />
      ) : (
        <DocMap docs={docs.data ?? []} busy={busy} />
      )}
    </div>
  )
}

// 给 Agent 的提示, 指向插件指引中的同名一节.
const firstPrompt = "用 pair 为这个项目编写产品文档：按指引中「在已有代码的仓库中引入 Pairwise」一节逐步进行，每写完一批就发起审阅。"

/** Empty 是还没有文档的项目: 自己新建一篇, 或把编写文档的提示交给 Agent. */
function Empty() {
  const [creating, setCreating] = useState(false)
  return (
    <div className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
      <FileTextIcon className="size-10 text-tertiary" strokeWidth={1.4} />
      <p className="text-[15px]">暂无文档</p>
      <div className="mt-1 flex flex-wrap justify-center gap-2">
        <Button variant="tinted" onClick={() => copy(firstPrompt, "已复制，粘贴给 Agent 即可")}>
          复制给 Agent 的提示
        </Button>
        <Button variant="gray" onClick={() => setCreating(true)}>
          新建文档…
        </Button>
      </div>
      <NewDoc open={creating} onOpenChange={setCreating} />
    </div>
  )
}

/** SessionRow 是一个正在工作的会话: 宿主与会话 ID、最近活动, 以及它最近写入的文档与等待回应的请求. */
function SessionRow({ activity: a, docs }: { activity: SessionActivity; docs: DocSummary[] }) {
  const { go } = useNav()
  const project = useProject()
  const now = useNow()
  const s = a.session
  const title = (id: string) => docs.find((d) => d.id === id)?.title || id
  const open = (id: string) => {
    const d = docs.find((x) => x.id === id)
    if (d) go({ view: "doc", project, kind: kindName(d.kind), id })
  }
  return (
    <div className="flex flex-col gap-1.5 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <div className="flex min-w-0 items-center gap-2 text-[13px]">
        <span className="size-2 shrink-0 rounded-full bg-confirmed" />
        <span className="shrink-0 font-medium">{s?.client || "未知宿主"}</span>
        <span className="min-w-0 truncate font-mono text-[12px] text-muted-foreground">{s?.id || s?.cwd || "未命名会话"}</span>
        <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">{duration(now - Number(a.lastAt))}前</span>
      </div>
      {(a.docs.length > 0 || a.waiting.length > 0) && (
        <div className="flex flex-wrap items-center gap-1.5 pl-4">
          {a.docs.map((id) => (
            <button
              key={id}
              type="button"
              onClick={() => open(id)}
              className="rounded-full bg-fill px-2.5 py-0.5 text-[12px] transition-colors hover:bg-muted"
            >
              {title(id)}
            </button>
          ))}
          {a.waiting.map((r) => (
            <button
              key={r.id}
              type="button"
              onClick={() => go({ view: "request", project, id: r.id })}
              className="rounded-full bg-primary/12 px-2.5 py-0.5 text-[12px] font-medium text-primary transition-colors hover:bg-primary/18"
            >
              等待回应：{r.title}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/**
 * DocMap 列出各篇文档及其引用关系: 流程在前, 模块在后; 每篇文档列出它引用的文档与引用它的文档.
 * 悬停一篇文档时, 与它有关的文档保持显示, 其余变淡.
 */
function DocMap({ docs, busy }: { docs: DocSummary[]; busy: Set<string> }) {
  const [hover, setHover] = useState<string | null>(null)
  const by = useMemo(() => {
    const m = new Map<string, string[]>()
    for (const d of docs) for (const r of d.refs) m.set(r, [...(m.get(r) ?? []), d.id])
    return m
  }, [docs])
  const related = (id: string) =>
    hover === null || id === hover || docs.find((d) => d.id === hover)?.refs.includes(id) || (by.get(hover) ?? []).includes(id)
  const groups = [
    [DocKind.FLOW, "流程"],
    [DocKind.MODULE, "模块"],
  ] as const
  return (
    <div className="mt-6 flex flex-col gap-6" onMouseLeave={() => setHover(null)}>
      {groups.map(([kind, label]) => {
        const list = docs.filter((d) => d.kind === kind)
        if (list.length === 0) return null
        return (
          <Group key={kind} header={label}>
            {list.map((d) => (
              <DocRow
                key={d.id}
                doc={d}
                docs={docs}
                refs={d.refs}
                by={by.get(d.id) ?? []}
                busy={busy.has(d.id)}
                dim={!related(d.id)}
                onHover={() => setHover(d.id)}
              />
            ))}
          </Group>
        )
      })}
    </div>
  )
}

function DocRow({
  doc: d,
  docs,
  refs,
  by,
  busy,
  dim,
  onHover,
}: {
  doc: DocSummary
  docs: DocSummary[]
  refs: string[]
  by: string[]
  busy: boolean
  dim: boolean
  onHover: () => void
}) {
  const { go } = useNav()
  const project = useProject()
  const open = (id: string) => {
    const x = docs.find((y) => y.id === id)
    if (x) go({ view: "doc", project, kind: kindName(x.kind), id })
  }
  const name = (id: string) => docs.find((x) => x.id === id)?.title || id
  const Icon = d.kind === DocKind.FLOW ? WorkflowIcon : FileTextIcon
  const review = reviewCount(d)
  return (
    <div
      role="link"
      tabIndex={0}
      onMouseEnter={onHover}
      onFocus={onHover}
      onClick={() => open(d.id)}
      onKeyDown={(e) => {
        if (e.key === "Enter") open(d.id)
      }}
      className={cn(
        "flex cursor-default flex-col gap-1 px-4 py-2.5 shadow-[inset_0_-0.5px_0_var(--border)] outline-none transition-[opacity,background-color] duration-150 last:shadow-none hover:bg-fill focus-visible:bg-fill",
        dim && "opacity-35",
      )}
    >
      <div className="flex min-w-0 items-center gap-2">
        <Icon className="size-4 shrink-0 text-primary" />
        <span className="min-w-0 truncate text-[15px]">{d.title || d.id}</span>
        <span className="min-w-0 truncate text-[12px] text-muted-foreground">{d.id}</span>
        {busy && <span aria-label="有会话正在改这篇文档" title="有会话正在改这篇文档" className="size-2 shrink-0 rounded-full bg-confirmed" />}
        <span className="ml-auto" />
        {review > 0 && <Capsule tone="pending">{review} 处待核对</Capsule>}
      </div>
      {(refs.length > 0 || by.length > 0) && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pl-6 text-[12px] text-muted-foreground">
          {refs.length > 0 && <Refs label="引用" ids={refs} name={name} open={open} />}
          {by.length > 0 && <Refs label="被引用" ids={by} name={name} open={open} />}
        </div>
      )}
    </div>
  )
}

function Refs({ label, ids, name, open }: { label: string; ids: string[]; name: (id: string) => string; open: (id: string) => void }) {
  return (
    <span className="flex flex-wrap items-center gap-1">
      {label}
      {ids.map((id) => (
        <button
          key={id}
          type="button"
          className="rounded-full bg-fill px-2 py-px text-foreground/80 transition-colors hover:bg-muted hover:text-foreground"
          onClick={(e) => {
            e.stopPropagation()
            open(id)
          }}
        >
          {name(id)}
        </button>
      ))}
    </span>
  )
}
