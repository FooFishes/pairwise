import { useMemo, useState } from "react"
import { FileTextIcon, WorkflowIcon } from "lucide-react"
import { cn } from "cn"

import { Capsule, Count, Group } from "@/components/kit"
import { NewDoc } from "@/components/new-doc"
import { SectionStrip } from "@/components/section-strip"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DocKind, type DocSummary, type SessionActivity } from "@/gen/pair/v1/pair_pb"
import { docRefs, groupDocs, sectionState, stateFill, stateNames, type SectionState } from "@/lib/graph"
import { useNav } from "@/lib/nav"
import { useDocs, useProject, useSessions } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { duration, useNow } from "@/lib/time"
import { copy, reviewCount } from "@/lib/ui"

const none: never[] = []

/** OverviewView 是项目总览: 正在工作的会话、核对进度与按分组列出的文档. */
export function OverviewView() {
  const docs = useDocs()
  const { data: sessions = none } = useSessions()
  // 正在被会话写入的文档.
  const busy = useMemo(() => new Set(sessions.flatMap((s) => s.docs)), [sessions])
  return (
    <div className="flex flex-col">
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
        <>
          <Progress docs={docs.data ?? []} />
          <DocList docs={docs.data ?? []} busy={busy} />
        </>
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

/** Progress 是项目的核对进度: 已确认的区块占全部区块的比例, 以及各状态的区块数. */
function Progress({ docs }: { docs: DocSummary[] }) {
  const sections = docs.flatMap((d) => d.sections)
  if (sections.length === 0) return null
  const count = (state: SectionState) => sections.filter((s) => sectionState(s) === state).length
  const parts = (["confirmed", "partial", "pending"] as const).map((state) => ({ state, n: count(state) })).filter((p) => p.n > 0)
  return (
    <div className="mt-6 flex flex-col gap-2.5 px-4">
      <div className="flex items-baseline gap-2">
        <span className="text-[28px] leading-none font-bold tracking-[-0.022em]"><Count value={count("confirmed")} /></span>
        <span className="text-[13px] text-muted-foreground">
          / {sections.length} 个区块已确认，{docs.length} 篇文档
        </span>
      </div>
      <div className="flex h-2 overflow-hidden rounded-full">
        {parts.map(({ state, n }) => (
          <span key={state} style={{ flexGrow: n }} className={cn("transition-[flex-grow] duration-500 ease-[cubic-bezier(0.3,0,0.1,1)]", stateFill[state])} />
        ))}
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
        {parts.map(({ state, n }) => (
          <span key={state} className="flex items-center gap-1.5">
            <span className={cn("size-2 rounded-full", stateFill[state])} />
            {stateNames[state]} <Count value={n} />
          </span>
        ))}
      </div>
    </div>
  )
}

/** DocList 按分组列出文档; 没有任何分组时按流程与模块列出. */
function DocList({ docs, busy }: { docs: DocSummary[]; busy: Set<string> }) {
  const refs = useMemo(() => docRefs(docs), [docs])
  const groups = groupDocs(docs)
  const lists = groups.some((g) => g.name)
    ? groups.map((g) => ({ label: g.name || "未分组", docs: g.docs }))
    : [
        { label: "流程", docs: docs.filter((d) => d.kind === DocKind.FLOW) },
        { label: "模块", docs: docs.filter((d) => d.kind === DocKind.MODULE) },
      ]
  return (
    <div className="mt-6 flex flex-col gap-6">
      {lists.map(
        (g) =>
          g.docs.length > 0 && (
            <Group key={g.label} header={g.label}>
              {g.docs.map((d) => (
                <DocRow
                  key={d.id}
                  doc={d}
                  busy={busy.has(d.id)}
                  out={new Set(refs.filter((r) => r.from === d.id).map((r) => r.to)).size}
                  into={new Set(refs.filter((r) => r.to === d.id).map((r) => r.from)).size}
                />
              ))}
            </Group>
          ),
      )}
    </div>
  )
}

/** DocRow 是一篇文档: 标题、引用与被引用的文档数、逐个区块的核对进度. */
function DocRow({ doc: d, busy, out, into }: { doc: DocSummary; busy: boolean; out: number; into: number }) {
  const { go } = useNav()
  const project = useProject()
  const open = (sec?: string) => go({ view: "doc", project, kind: kindName(d.kind), id: d.id, sec })
  const Icon = d.kind === DocKind.FLOW ? WorkflowIcon : FileTextIcon
  const review = reviewCount(d)
  return (
    <div
      role="link"
      tabIndex={0}
      onClick={() => open()}
      onKeyDown={(e) => {
        if (e.key === "Enter") open()
      }}
      className="flex min-h-12 cursor-default flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5 shadow-[inset_0_-0.5px_0_var(--border)] outline-none transition-colors duration-150 last:shadow-none hover:bg-fill focus-visible:bg-fill"
    >
      <span className="flex min-w-48 flex-1 items-center gap-2">
        <Icon className="size-4 shrink-0 text-primary" />
        <span className="min-w-0 truncate text-[15px]">{d.title || d.id}</span>
        {busy && <span aria-label="有会话正在改这篇文档" title="有会话正在改这篇文档" className="size-2 shrink-0 rounded-full bg-confirmed" />}
      </span>
      <span className="flex shrink-0 gap-2.5 text-[12px] text-muted-foreground tabular-nums">
        <span title={`引用 ${out} 篇文档`}>→ {out}</span>
        <span title={`被 ${into} 篇文档引用`}>← {into}</span>
      </span>
      <SectionStrip sections={d.sections} onOpen={open} className="w-40 shrink-0" />
      <span className="flex w-24 shrink-0 justify-end">
        {review > 0 ? <Capsule tone="pending">{review} 处待核对</Capsule> : d.sectionCount > 0 && <Capsule tone="confirmed">已确认</Capsule>}
      </span>
    </div>
  )
}
