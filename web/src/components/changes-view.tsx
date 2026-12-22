import { useMemo, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { diffLines } from "diff"
import { ChevronRightIcon, HistoryIcon } from "lucide-react"
import { cn } from "cn"

import { Group } from "@/components/kit"
import { ProjectTabs } from "@/components/project-tabs"
import { Skeleton } from "@/components/ui/skeleton"
import { ChangePartKind, type Change, type ChangePart } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useChanges, useProject } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { timeOfDay } from "@/lib/time"
import { fade } from "@/lib/ui"

/** ChangesView 按时间列出 Agent 最近的改动, 新的在前; 展开一次改动可以逐处查看前后差别. */
export function ChangesView() {
  const q = useChanges()
  const days = useMemo(() => {
    const out: [string, Change[]][] = []
    for (const c of q.data ?? []) {
      const day = new Date(Number(c.at)).toLocaleDateString("zh-CN", { month: "long", day: "numeric", weekday: "short" })
      if (out.at(-1)?.[0] === day) out.at(-1)![1].push(c)
      else out.push([day, [c]])
    }
    return out
  }, [q.data])
  return (
    <div className="flex flex-col">
      <ProjectTabs tab="changes" />
      {q.isPending ? (
        <Skeleton className="mt-6 h-44 rounded-2xl" />
      ) : days.length === 0 ? (
        <div className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
          <HistoryIcon className="size-10 text-tertiary" strokeWidth={1.4} />
          <p className="text-[15px]">还没有改动</p>
        </div>
      ) : (
        <div className="mt-6 flex flex-col gap-6">
          {days.map(([day, list]) => (
            <Group key={day} header={day}>
              {list.map((c) => (
                <ChangeRow key={c.id} change={c} />
              ))}
            </Group>
          ))}
        </div>
      )}
    </div>
  )
}

const partLabel = (p: ChangePart) =>
  p.kind === ChangePartKind.PREAMBLE ? "前言" : p.kind === ChangePartKind.SKETCH ? `草图「${p.title}」` : p.title || p.id

/** ChangeRow 是一次写入: 时间、文档、会话与改动的各处; 展开后列出每一处的前后差别. */
function ChangeRow({ change: c }: { change: Change }) {
  const [open, setOpen] = useState(false)
  const { go } = useNav()
  const project = useProject()
  return (
    <div className="shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full min-w-0 items-start gap-3 px-4 py-2.5 text-left outline-none transition-colors hover:bg-fill focus-visible:bg-fill"
      >
        <span className="w-11 shrink-0 pt-px text-[13px] text-muted-foreground tabular-nums">{timeOfDay(Number(c.at))}</span>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-2">
            <span className="truncate text-[15px]">{c.docTitle || c.docId}</span>
            {c.created && <span className="shrink-0 text-[12px] text-confirmed">新建</span>}
            {c.deleted && <span className="shrink-0 text-[12px] text-destructive">已删除</span>}
          </span>
          <span className="truncate text-[12px] text-muted-foreground">
            {c.parts.map(partLabel).join("、")}
            <span className="mx-1.5 text-tertiary">·</span>
            {c.session?.client || "未知宿主"} {c.session?.id}
          </span>
        </span>
        <ChevronRightIcon className={cn("mt-1 size-4 shrink-0 text-tertiary transition-transform duration-200", open && "rotate-90")} strokeWidth={2.4} />
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div {...fade} className="flex flex-col gap-3 px-4 pb-4">
            {c.parts.map((p, i) => (
              <div key={i} className="flex flex-col gap-1">
                {/* 删除的文档已不存在, 标签只作说明. */}
                {c.deleted ? (
                  <span className="text-[12px] font-medium text-muted-foreground">{partLabel(p)}</span>
                ) : (
                  <button
                    type="button"
                    className="w-fit text-[12px] font-medium text-muted-foreground hover:text-primary"
                    onClick={() =>
                      go({ view: "doc", project, kind: kindName(c.kind), id: c.docId, sec: p.id.split("/")[0] || undefined })
                    }
                  >
                    {partLabel(p)}
                  </button>
                )}
                <LineDiff before={p.before} after={p.after} />
              </div>
            ))}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

/** LineDiff 按行对比前后原文: 删去的行与加入的行分别着色, 其余行照常显示. */
function LineDiff({ before, after }: { before: string; after: string }) {
  const parts = useMemo(() => diffLines(before, after), [before, after])
  return (
    <pre className="overflow-x-auto rounded-xl bg-fill py-2 font-mono text-[12px] leading-5 whitespace-pre-wrap">
      {parts.map((p, i) =>
        p.value.replace(/\n$/, "").split("\n").map((line, j) => (
          <div
            key={`${i}.${j}`}
            className={cn("px-3", p.added && "bg-inserted", p.removed && "bg-removed text-muted-foreground line-through decoration-foreground/30")}
          >
            <span className="mr-2 inline-block w-2 text-tertiary select-none">{p.added ? "+" : p.removed ? "−" : " "}</span>
            {line || " "}
          </div>
        )),
      )}
    </pre>
  )
}
