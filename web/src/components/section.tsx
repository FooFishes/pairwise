import { lazy, Suspense, useMemo, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { diffWords } from "diff"
import { CheckIcon, GitCompareArrowsIcon, LightbulbIcon, PencilIcon } from "lucide-react"
import { cn } from "cn"

import { Blocks } from "@/components/blocks"
import { Capsule } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { SectionStatus, type Doc, type Section } from "@/gen/pair/v1/pair_pb"
import { useConfirm, useSectionDiff } from "@/lib/queries"
import { anchorId, errorText } from "@/lib/rpc"
import { fade, isPending } from "@/lib/ui"

// 编辑器只在进入编辑态时加载, 不拖慢首屏.
const SectionEditor = lazy(() => import("@/components/section-editor").then((m) => ({ default: m.SectionEditor })))

/** SectionView 是一个区块: 富视觉正文、待核对与假设的轻高亮、确认、按需字词差异与就地编辑. children 附在区块末尾. */
export function SectionView({
  doc,
  section: s,
  eyebrow,
  children,
}: {
  doc: Doc
  section: Section
  // eyebrow 显示在标题上方, 如过目视图中的所属文档.
  eyebrow?: ReactNode
  children?: ReactNode
}) {
  const confirm = useConfirm()
  const [editing, setEditing] = useState(false)
  const [showDiff, setShowDiff] = useState(false)
  const target = `${doc.id}#${s.id}`
  const pending = isPending(s)
  const diffable = s.status === SectionStatus.PENDING && s.confirmedHash !== ""
  const diffing = diffable && showDiff

  return (
    <motion.section
      id={anchorId(s.id)}
      layout="position"
      {...fade}
      className={cn(
        "relative scroll-mt-20 rounded-2xl bg-card p-4 shadow-card transition-shadow duration-300 ring-inset",
        s.status === SectionStatus.PENDING && !editing && "ring-1 ring-pending/35",
      )}
    >
      {eyebrow}
      {/* 标题行高度等于标题行高, 按钮上下等量溢出, 不撑高卡片的上内边距. */}
      <header className="flex h-6 items-center gap-2">
        <h2 className="min-w-0 truncate text-[17px] leading-6 font-semibold tracking-[-0.01em]">{s.title}</h2>
        <AnimatePresence initial={false}>
          {s.status === SectionStatus.PENDING && !editing && (
            <motion.span {...fade} className="flex">
              <Capsule tone="pending">待核对</Capsule>
            </motion.span>
          )}
        </AnimatePresence>
        {!editing && (
          // 最右侧是图标时按图标笔画对齐卡片内边距, 是「确认」胶囊时按胶囊外缘对齐.
          <div className={cn("-my-1 ml-auto flex shrink-0 items-center gap-0.5", !pending && "-mr-2")}>
            {diffable && (
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-pressed={showDiff}
                    aria-label={showDiff ? "返回正文" : "对比确认原文"}
                    className="aria-pressed:bg-primary/12 aria-pressed:text-primary"
                    onClick={() => setShowDiff((v) => !v)}
                  >
                    <GitCompareArrowsIcon />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{showDiff ? "返回正文" : "对比确认原文"}</TooltipContent>
              </Tooltip>
            )}
            <Tooltip>
              <TooltipTrigger asChild>
                <Button variant="ghost" size="icon" aria-label="编辑" onClick={() => setEditing(true)}>
                  <PencilIcon />
                </Button>
              </TooltipTrigger>
              <TooltipContent>编辑</TooltipContent>
            </Tooltip>
            {pending && (
              <Button variant="tinted" size="sm" className="ml-1.5 h-6 rounded-full pr-3 pl-2.5" disabled={confirm.isPending} onClick={() => confirm.mutate(target)}>
                <CheckIcon strokeWidth={2.6} />
                确认
              </Button>
            )}
          </div>
        )}
      </header>

      <AnimatePresence mode="wait" initial={false}>
        {editing ? (
          <motion.div key="edit" {...fade} className="mt-3">
            <Suspense fallback={<Skeleton className="h-32 rounded-xl" />}>
              <SectionEditor doc={doc} section={s} onDone={() => setEditing(false)} />
            </Suspense>
          </motion.div>
        ) : (
          <motion.div key={diffing ? "diff" : "body"} {...fade} className="mt-2">
            {diffing ? <SectionDiff target={target} hash={s.hash} /> : <Blocks blocks={s.blocks} />}
            {s.assumptions.length > 0 && <Assumptions items={s.assumptions.map((a) => a.text)} />}
          </motion.div>
        )}
      </AnimatePresence>
      {children}
    </motion.section>
  )
}

/** Assumptions 列出 Agent 自行补充、待开发者确认的细节. */
export function Assumptions({ items }: { items: string[] }) {
  return (
    <div className="mt-3 flex flex-col gap-1.5 rounded-xl bg-pending/[0.08] px-3.5 py-3">
      <div className="flex items-center gap-1.5 text-[13px] font-semibold text-pending">
        <LightbulbIcon className="-ml-[3.5px] size-3.5" strokeWidth={2.4} />
        假设
      </div>
      <ul className="flex flex-col gap-1">
        {items.map((text, i) => (
          <li key={i} className="flex gap-2 text-[14px] leading-relaxed">
            <span className="mt-[0.6em] size-1 shrink-0 rounded-full bg-pending" />
            <span>{text}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
const segmenter = new Intl.Segmenter("zh", { granularity: "word" })

// 标题行的锚点注释不属于可读内容, 对比前去掉.
const stripAnchors = (text: string) => text.replace(/[ \t]*<!--[ \t]*#[A-Za-z0-9_-]+[ \t]*-->/g, "")

/** SectionDiff 以确认原文为基准高亮当前内容中改动的字词. */
function SectionDiff({ target, hash }: { target: string; hash: string }) {
  const q = useSectionDiff(target, hash)
  const parts = useMemo(
    () => q.data?.available && diffWords(stripAnchors(q.data.confirmed), stripAnchors(q.data.current), { intlSegmenter: segmenter }),
    [q.data],
  )
  if (q.isPending) return <Skeleton className="h-20 rounded-xl" />
  if (q.isError) return <p className="text-[13px] text-destructive">{errorText(q.error)}</p>
  if (!parts) return <p className="text-[13px] text-muted-foreground">{q.data?.reason || "未找到确认原文"}</p>
  return (
    <div className="trim rounded-xl bg-fill p-3.5 text-[14px] leading-6 break-words whitespace-pre-wrap">
      {parts.map((p, i) =>
        p.added ? (
          <ins key={i} className="rounded-[3px] bg-inserted no-underline">
            {p.value}
          </ins>
        ) : p.removed ? (
          <del key={i} className="rounded-[3px] bg-removed text-muted-foreground decoration-foreground/40">
            {p.value}
          </del>
        ) : (
          <span key={i}>{p.value}</span>
        ),
      )}
    </div>
  )
}
