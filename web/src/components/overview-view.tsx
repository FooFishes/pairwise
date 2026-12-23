import { useState } from "react"
import { FileTextIcon } from "lucide-react"

import { Count, Group } from "@/components/kit"
import { NewDoc } from "@/components/new-doc"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DocKind, type DocSummary, type SessionActivity } from "@/gen/pair/v1/pair_pb"
import { groupDocs, sectionState } from "@/lib/graph"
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
          <DocList docs={docs.data ?? []} />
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

/** SessionRow 是一个正在工作的会话: 宿主、写入的文档数与最近活动, 以及等待回应的请求; 悬停时提示会话 ID 与文档的标题. */
function SessionRow({ activity: a, docs }: { activity: SessionActivity; docs: DocSummary[] }) {
  const { go } = useNav()
  const project = useProject()
  const now = useNow()
  const s = a.session
  const title = (id: string) => docs.find((d) => d.id === id)?.title || id
  return (
    <div className="flex flex-col gap-1.5 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <div className="flex min-w-0 items-center gap-2 text-[13px]">
        <span className="size-1.5 shrink-0 rounded-full bg-confirmed" />
        <span title={s?.id || s?.cwd} className="shrink-0">{s?.client || "未知宿主"}</span>
        {a.docs.length > 0 && (
          <span title={a.docs.map(title).join("\n")} className="min-w-0 truncate text-muted-foreground">
            改动了 {a.docs.length} 篇文档
          </span>
        )}
        <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">{duration(now - Number(a.lastAt))}前</span>
      </div>
      {a.waiting.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 pl-4">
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

/** Progress 是项目的核对进度: 已确认的区块占全部区块的比例. */
function Progress({ docs }: { docs: DocSummary[] }) {
  const sections = docs.flatMap((d) => d.sections)
  if (sections.length === 0) return null
  const done = sections.filter((s) => sectionState(s) === "confirmed").length
  return (
    <div className="mt-6 flex items-center gap-4 px-4 text-[13px] text-muted-foreground">
      <span className="shrink-0">
        已确认 <Count value={done} /> / {sections.length} 个区块
      </span>
      <span className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
        <span style={{ width: `${(done / sections.length) * 100}%` }} className="block h-full rounded-full bg-confirmed transition-[width] duration-500 ease-[cubic-bezier(0.3,0,0.1,1)]" />
      </span>
    </div>
  )
}

/** DocList 按分组列出文档; 没有任何分组时按流程与模块列出. */
function DocList({ docs }: { docs: DocSummary[] }) {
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
                <DocRow key={d.id} doc={d} />
              ))}
            </Group>
          ),
      )}
    </div>
  )
}

/** DocRow 是一篇文档: 标题与待核对数. */
function DocRow({ doc: d }: { doc: DocSummary }) {
  const { go } = useNav()
  const project = useProject()
  const review = reviewCount(d)
  return (
    <button
      type="button"
      onClick={() => go({ view: "doc", project, kind: kindName(d.kind), id: d.id })}
      className="flex h-12 w-full cursor-default items-center gap-3 px-4 text-left shadow-[inset_0_-0.5px_0_var(--border)] outline-none transition-colors duration-150 last:shadow-none hover:bg-fill focus-visible:bg-fill"
    >
      <span className="min-w-0 flex-1 truncate text-[15px]">{d.title || d.id}</span>
      <span className="shrink-0 text-[13px] text-muted-foreground tabular-nums">{review > 0 ? `${review} 处待核对` : d.sectionCount > 0 && "已确认"}</span>
    </button>
  )
}
