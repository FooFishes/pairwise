import { useEffect, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { CheckCircle2Icon, EllipsisIcon, FileTextIcon, TriangleAlertIcon } from "lucide-react"
import { toast } from "sonner"
import { cn } from "cn"

import { Blocks } from "@/components/blocks"
import { GroupDialog, type GroupTarget } from "@/components/group-dialog"
import { Collapse, LargeTitle, Segmented } from "@/components/kit"
import { MenuButton, type Action } from "@/components/menu"
import { NoteList } from "@/components/note"
import { SectionView } from "@/components/section"
import { DocSourceEditor } from "@/components/section-editor"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { BlockKind, DocKind, Severity, type Doc, type Section } from "@/gen/pair/v1/pair_pb"
import { copyMarkdown, downloadMarkdown } from "@/lib/export"
import { DocContext, useNav, type DocRoute } from "@/lib/nav"
import { useSectionNotes } from "@/lib/notes"
import { useConfirm, useDeleteDoc, useDoc, useProject } from "@/lib/queries"
import { anchorId, errorText, hasBlock, isNotFound, kindNames } from "@/lib/rpc"
import { copy, fade, isPending, plainTitle, scrollToSection } from "@/lib/ui"

const none: never[] = []

export type Filter = "all" | "pending" | "workaround"

export function DocView({ route, filter, setFilter }: { route: DocRoute; filter: Filter; setFilter: (f: Filter) => void }) {
  const kind = kindNames[route.kind]
  const q = useDoc(kind, route.id)
  const confirm = useConfirm()
  const { go } = useNav()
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
      <div className="mt-3 flex gap-8">
        <div className="flex min-w-0 flex-1 flex-col gap-3">
          <AnimatePresence initial={false}>
            {visible.map((s) => (
              <SectionView key={s.id} doc={doc} section={s} pendingOnly={mode === "pending"} located={s.id === route.sec} />
            ))}
          </AnimatePresence>
        </div>
        {visible.length > 1 && <DocRail sections={visible} onOpen={(sec) => go({ ...route, sec })} />}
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

/** DocMenu 是文档的更多操作: 编辑源码、移到分组、导出、复制引用与删除. */
function DocMenu({ doc, onEditSource }: { doc: Doc; onEditSource: () => void }) {
  const project = useProject()
  const { go, docs } = useNav()
  const summary = docs.find((d) => d.id === doc.id)
  const [moving, setMoving] = useState<GroupTarget>()
  const del = useDeleteDoc()
  const actions: Action[] = [
    { label: "编辑源码", onSelect: onEditSource },
    { label: "移到分组…", onSelect: () => summary && setMoving({ doc: summary }) },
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
    <>
      <MenuButton actions={actions}>
        <Button variant="ghost" size="icon" aria-label="更多操作" className="-mr-1.5 rounded-full">
          <EllipsisIcon />
        </Button>
      </MenuButton>
      <GroupDialog target={moving} docs={docs} onClose={() => setMoving(undefined)} />
    </>
  )
}

function DocHeader({ doc }: { doc: Doc }) {
  const { openTarget } = useNav()
  const [scope, setScope] = useState(false)
  return (
    <div className="flex flex-col gap-3">
      <LargeTitle
        eyebrow={<span className="text-[13px] font-semibold text-primary">{doc.group ? `${doc.group} · ${kindLabel[doc.kind]}` : kindLabel[doc.kind]}</span>}
        title={doc.title || doc.id}
        subtitle={
          <span className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span className="font-mono text-[12px]">{doc.path}</span>
            {doc.scope.length > 0 && (
              <button type="button" aria-expanded={scope} className="transition-colors hover:text-foreground" onClick={() => setScope((v) => !v)}>
                对应 {doc.scope.length} 组源码
              </button>
            )}
          </span>
        }
      />
      <Collapse open={scope}>
        <div className="flex flex-wrap items-center gap-1.5">
          {doc.scope.map((g) => (
            <span key={g} className="rounded-full bg-fill px-2.5 py-0.5 font-mono text-[12px] text-muted-foreground">
              {g}
            </span>
          ))}
        </div>
      </Collapse>
      {doc.refs.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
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

/** DocRail 是正文右侧的目录: 每个区块一行, 随滚动标出所在的区块. 窗口较窄时不显示. */
function DocRail({ sections, onOpen }: { sections: Section[]; onOpen: (sec: string) => void }) {
  const [here, setHere] = useState("")
  const ids = sections.map((s) => s.id).join()
  useEffect(() => {
    const els = ids.split(",").flatMap((id) => document.getElementById(anchorId(id)) ?? [])
    const scroller = els[0]?.closest("main")
    if (!scroller) return
    // 所在的区块是标题已经滚过视口上方三分之一处的最后一个.
    const update = () => {
      const line = scroller.getBoundingClientRect().top + scroller.clientHeight / 3
      const passed = els.filter((el) => el.getBoundingClientRect().top <= line)
      setHere((passed.at(-1) ?? els[0]).id)
    }
    update()
    scroller.addEventListener("scroll", update, { passive: true })
    return () => scroller.removeEventListener("scroll", update)
  }, [ids])
  return (
    <nav aria-label="目录" className="sticky top-20 hidden max-h-[calc(100dvh-10rem)] w-40 shrink-0 flex-col self-start overflow-y-auto min-[1360px]:flex">
      {sections.map((s) => {
        const on = here === anchorId(s.id)
        return (
          <button
            key={s.id}
            type="button"
            aria-current={on || undefined}
            onClick={() => onOpen(s.id)}
            className={cn(
              "relative flex min-h-7 items-center gap-2 rounded-md py-1 pr-2 pl-3 text-left text-[13px] leading-5 text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40",
              on && "text-foreground",
            )}
          >
            {/* 指示条在各行之间滑动, 不逐行闪现. */}
            {on && <motion.span layoutId="rail" className="absolute inset-y-1.5 left-0 w-0.5 rounded-full bg-primary" />}
            <span className="min-w-0 flex-1">{plainTitle(s.title)}</span>
            {isPending(s) && <span aria-label="待核对" className="size-1.5 shrink-0 rounded-full bg-pending" />}
          </button>
        )
      })}
    </nav>
  )
}

const kindLabel: Record<number, string> = { [DocKind.MODULE]: "模块", [DocKind.FLOW]: "流程" }
