import { useEffect } from "react"
import { AnimatePresence, motion } from "motion/react"
import { CheckCircle2Icon, TriangleAlertIcon } from "lucide-react"
import { cn } from "cn"

import { Blocks } from "@/components/blocks"
import { LargeTitle, Segmented } from "@/components/kit"
import { SectionView } from "@/components/section"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { BlockKind, DocKind, Severity, type Doc } from "@/gen/pair/v1/pair_pb"
import { DocContext, useNav, type DocRoute } from "@/lib/nav"
import { useConfirm, useDoc } from "@/lib/queries"
import { errorText, hasBlock, isNotFound, kindNames } from "@/lib/rpc"
import { fade, isPending, scrollToSection } from "@/lib/ui"

export type Filter = "all" | "pending" | "workaround"

export function DocView({ route, filter, setFilter }: { route: DocRoute; filter: Filter; setFilter: (f: Filter) => void }) {
  const kind = kindNames[route.kind]
  const q = useDoc(kind, route.id)
  const confirm = useConfirm()

  // 文档渲染完成后再定位区块, 重复跳转到同一区块时依靠 seq 再次触发.
  const docId = q.data?.id
  useEffect(() => {
    if (!docId || !route.sec) return
    const frame = requestAnimationFrame(() => scrollToSection(route.sec!))
    return () => cancelAnimationFrame(frame)
  }, [docId, route.sec, route.seq])

  if (q.isPending) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-8 w-52" />
        <Skeleton className="h-4 w-64" />
        <Skeleton className="mt-6 h-44 rounded-2xl" />
        <Skeleton className="h-32 rounded-2xl" />
      </div>
    )
  }
  if (q.isError) {
    return <p className="py-24 text-center text-[15px] text-muted-foreground">{isNotFound(q.error) ? "未找到该文档" : errorText(q.error)}</p>
  }

  const doc = q.data
  const pendingCount = doc.sections.filter(isPending).length
  const workarounds = doc.sections.filter((s) => hasBlock(s.blocks, BlockKind.WORKAROUND)).length
  // 文档中没有过渡项时该筛选不显示, 也不再生效.
  const mode = filter === "workaround" && workarounds === 0 ? "all" : filter
  const visible = doc.sections.filter(
    (s) =>
      s.id === route.sec ||
      mode === "all" ||
      (mode === "pending" ? isPending(s) : hasBlock(s.blocks, BlockKind.WORKAROUND)),
  )
  const items: { value: Filter; label: string; count?: number }[] = [
    { value: "all", label: "全部" },
    { value: "pending", label: "待核对", count: pendingCount },
  ]
  if (workarounds > 0) items.push({ value: "workaround", label: "过渡项", count: workarounds })

  return (
    <DocContext value={doc}>
      <DocHeader doc={doc} />
      <div className="material sticky top-0 z-10 -mx-4 mt-3 flex items-center gap-2 px-4 py-2.5">
        <Segmented value={mode} onChange={setFilter} items={items} />
        <AnimatePresence initial={false}>
          {pendingCount > 0 && (
            <motion.div {...fade} className="ml-auto">
              <Button variant="plain" className="-mr-2 px-2" disabled={confirm.isPending} onClick={() => confirm.mutate(doc.id)}>
                全部确认
              </Button>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
      {doc.preambleBlocks.length > 0 && mode === "all" && (
        // 前言区的一级标题即文档标题, 已在页头显示.
        <Blocks blocks={doc.preambleBlocks} className="mt-2 [&_.md>h1]:hidden" />
      )}
      <div className="mt-3 flex flex-col gap-3">
        <AnimatePresence initial={false}>
          {visible.map((s) => (
            <SectionView key={s.id} doc={doc} section={s} pendingOnly={mode === "pending"} />
          ))}
        </AnimatePresence>
      </div>
      <AnimatePresence>
        {doc.sections.length > 0 && visible.length === 0 && (
          <motion.div {...fade} className="flex flex-col items-center gap-2 py-20 text-muted-foreground">
            {mode === "pending" && <CheckCircle2Icon className="size-9 text-confirmed" strokeWidth={1.6} />}
            <p className="text-[15px]">{mode === "pending" ? "全部区块已确认" : "没有符合筛选条件的区块"}</p>
          </motion.div>
        )}
      </AnimatePresence>
    </DocContext>
  )
}

function DocHeader({ doc }: { doc: Doc }) {
  const { openTarget } = useNav()
  return (
    <div className="flex flex-col gap-3">
      <LargeTitle
        eyebrow={<span className="text-[13px] font-semibold text-primary">{kindLabel[doc.kind]}</span>}
        title={doc.title || doc.id}
        subtitle={<span className="font-mono text-[12px]">{doc.path}</span>}
      />
      {(doc.scope.length > 0 || doc.refs.length > 0) && (
        <div className="flex flex-wrap items-center gap-1.5">
          {doc.scope.map((g) => (
            <span key={g} className="rounded-full bg-fill px-2.5 py-0.5 font-mono text-[12px] text-muted-foreground">
              {g}
            </span>
          ))}
          {doc.refs.map((r) => (
            <button
              key={r}
              type="button"
              className="rounded-full bg-primary/10 px-2.5 py-0.5 text-[12px] font-medium text-primary transition-colors hover:bg-primary/16"
              onClick={() => openTarget(r)}
            >
              @{r}
            </button>
          ))}
        </div>
      )}
      {doc.diagnostics.length > 0 && (
        <ul className="flex flex-col gap-1.5 rounded-2xl bg-card p-4 text-[13px] shadow-card">
          {doc.diagnostics.map((d, i) => (
            <li key={i} className="flex gap-2">
              <TriangleAlertIcon
                className={cn("mt-0.5 size-3.5 shrink-0", d.severity === Severity.ERROR ? "text-destructive" : "text-pending")}
                strokeWidth={2.4}
              />
              {d.line > 0 && <span className="shrink-0 font-mono text-muted-foreground">L{d.line}</span>}
              <span className="min-w-0">{d.message}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

const kindLabel: Record<number, string> = { [DocKind.MODULE]: "模块", [DocKind.FLOW]: "流程" }
