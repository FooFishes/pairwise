import { AnimatePresence, motion } from "motion/react"
import { CheckCircle2Icon, TriangleAlertIcon } from "lucide-react"
import { cn } from "cn"

import { Group } from "@/components/kit"
import { ProjectTabs } from "@/components/project-tabs"
import { Skeleton } from "@/components/ui/skeleton"
import { Severity, type Diagnostic } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useCheck, useProject } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { fade } from "@/lib/ui"

/** CheckView 是项目的校验结果: 与 pair check 相同的错误与警告, 按文件分组, 点选进入对应文档. */
export function CheckView() {
  const q = useCheck()
  const groups = new Map<string, Diagnostic[]>()
  for (const d of q.data ?? []) groups.set(d.path, [...(groups.get(d.path) ?? []), d])
  return (
    <div className="flex flex-col">
      <ProjectTabs tab="check" />
      {q.isPending ? (
        <Skeleton className="mt-6 h-32 rounded-2xl" />
      ) : (
        <AnimatePresence initial={false} mode="popLayout">
          {groups.size === 0 ? (
            <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
              <CheckCircle2Icon className="size-10 text-confirmed" strokeWidth={1.4} />
              <p className="text-[15px]">没有发现问题</p>
            </motion.div>
          ) : (
            <motion.div key="list" {...fade} className="mt-6 flex flex-col gap-6">
              {[...groups].map(([path, list]) => (
                <FileGroup key={path} path={path} diagnostics={list} />
              ))}
            </motion.div>
          )}
        </AnimatePresence>
      )}
    </div>
  )
}

function FileGroup({ path, diagnostics }: { path: string; diagnostics: Diagnostic[] }) {
  const { go, docs } = useNav()
  const project = useProject()
  const doc = docs.find((d) => d.path === path)
  const open = doc && (() => go({ view: "doc", project, kind: kindName(doc.kind), id: doc.id }))
  return (
    <Group
      header={
        <>
          {doc ? (
            <button type="button" className="min-w-0 truncate font-medium text-foreground/80 hover:text-primary" onClick={open}>
              {doc.title || doc.id}
            </button>
          ) : null}
          <span className="min-w-0 truncate font-mono text-[12px]">{path || "项目"}</span>
        </>
      }
    >
      {diagnostics.map((d, i) => (
        <div key={i} className="flex gap-2.5 px-4 py-3 text-[13px] shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
          <TriangleAlertIcon
            className={cn("mt-0.5 size-3.5 shrink-0", d.severity === Severity.ERROR ? "text-destructive" : "text-pending")}
            strokeWidth={2.4}
          />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <div className="flex min-w-0 gap-2">
              {d.line > 0 && <span className="shrink-0 font-mono text-muted-foreground tabular-nums">L{d.line}</span>}
              <span className="min-w-0 leading-snug">{d.message}</span>
            </div>
            {d.fix && <p className="leading-snug whitespace-pre-wrap text-muted-foreground">{d.fix}</p>}
          </div>
        </div>
      ))}
    </Group>
  )
}
