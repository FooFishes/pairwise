import { useEffect, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { CheckCircle2Icon, EllipsisIcon, FileTextIcon, TriangleAlertIcon } from "lucide-react"
import { toast } from "sonner"
import { cn } from "cn"

import { Blocks } from "@/components/blocks"
import { LargeTitle, Segmented } from "@/components/kit"
import { MenuButton, type Action } from "@/components/menu"
import { NoteList } from "@/components/note"
import { SectionView } from "@/components/section"
import { DocSourceEditor } from "@/components/section-editor"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { BlockKind, DocKind, Severity, type Doc } from "@/gen/pair/v1/pair_pb"
import { copyMarkdown, downloadMarkdown } from "@/lib/export"
import { DocContext, useNav, type DocRoute } from "@/lib/nav"
import { useSectionNotes } from "@/lib/notes"
import { useConfirm, useDeleteDoc, useDoc, useProject } from "@/lib/queries"
import { errorText, hasBlock, isNotFound, kindNames } from "@/lib/rpc"
import { copy, fade, isPending, scrollToSection } from "@/lib/ui"

const none: never[] = []

export type Filter = "all" | "pending" | "workaround"

export function DocView({ route, filter, setFilter }: { route: DocRoute; filter: Filter; setFilter: (f: Filter) => void }) {
  const kind = kindNames[route.kind]
  const q = useDoc(kind, route.id)
  const confirm = useConfirm()
  // 落在总览草图上的意见.
  const notes = useSectionNotes(route.id, "", none).rest
  // 整篇编辑源码时以编辑器代替区块列表.
  const [source, setSource] = useState(false)

  // 文档渲染完成后再定位区块, 重复跳转到同一区块时依靠 seq 再次触发.
  const docId = q.data?.id
  useEffect(() => {
    if (!docId || !route.sec) return
    let stop: (() => void) | undefined
    const frame = requestAnimationFrame(() => (stop = scrollToSection(route.sec!)))
    return () => {
      cancelAnimationFrame(frame)
      stop?.()
    }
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

  if (source) {
    return (
      <DocContext value={doc}>
        <DocHeader doc={doc} />
        <motion.div {...fade} className="mt-5">
          <DocSourceEditor doc={doc} onDone={() => setSource(false)} />
        </motion.div>
      </DocContext>
    )
  }

  return (
    <DocContext value={doc}>
      <DocHeader doc={doc} />
      <div className="material bleed sticky top-0 z-10 mt-3 flex items-center gap-2 py-2.5">
        <Segmented value={mode} onChange={setFilter} items={items} />
        <div className="ml-auto flex items-center gap-1">
          <AnimatePresence initial={false}>
            {pendingCount > 0 && (
              <motion.div {...fade}>
                <Button variant="plain" className="px-2" disabled={confirm.isPending} onClick={() => confirm.mutate(doc.id)}>
                  全部确认
                </Button>
              </motion.div>
            )}
          </AnimatePresence>
          <DocMenu doc={doc} onEditSource={() => setSource(true)} />
        </div>
      </div>
      {doc.preambleBlocks.length > 0 && mode === "all" && (
        // 前言区的一级标题即文档标题, 已在页头显示.
        <Blocks blocks={doc.preambleBlocks} className="mt-2 [&_.md>h1]:hidden" />
      )}
      {mode === "all" && <NoteList notes={notes} className="pt-3" />}
      <div className="mt-3 flex flex-col gap-3">
        <AnimatePresence initial={false}>
          {visible.map((s) => (
            <SectionView key={s.id} doc={doc} section={s} pendingOnly={mode === "pending"} located={s.id === route.sec} />
          ))}
        </AnimatePresence>
      </div>
      {doc.sections.length === 0 && (
        <div className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
          <FileTextIcon className="size-10 text-tertiary" strokeWidth={1.4} />
          <p className="text-[15px]">暂无区块</p>
          <Button variant="tinted" onClick={() => setSource(true)}>
            编辑源码
          </Button>
        </div>
      )}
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

/** DocMenu 是文档的更多操作: 编辑源码、导出、复制引用与删除. */
function DocMenu({ doc, onEditSource }: { doc: Doc; onEditSource: () => void }) {
  const project = useProject()
  const { go } = useNav()
  const del = useDeleteDoc()
  const actions: Action[] = [
    { label: "编辑源码", onSelect: onEditSource },
    { label: "复制为 Markdown", separated: true, onSelect: () => void copyMarkdown(project, [doc.id]) },
    { label: "下载为 Markdown", onSelect: () => void downloadMarkdown(project, [doc.id], doc.id) },
    { label: "复制引用", onSelect: () => copy(`@${doc.id}`, "已复制引用") },
    {
      label: "删除文档",
      armed: "确认删除",
      destructive: true,
      separated: true,
      onSelect: () =>
        del.mutate(
          { id: doc.id, base: doc.base },
          {
            onSuccess: () => {
              toast(`已删除「${doc.title || doc.id}」`)
              go({ view: "project", project })
            },
            onError: (err) => toast.error(errorText(err).split("\n")[0]),
          },
        ),
    },
  ]
  return (
    <MenuButton actions={actions}>
      <Button variant="ghost" size="icon" aria-label="更多操作" className="-mr-1.5 rounded-full">
        <EllipsisIcon />
      </Button>
    </MenuButton>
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
