import { lazy, Suspense, useMemo, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { diffWords } from "diff"
import { CheckIcon, GitCompareArrowsIcon, PencilIcon } from "lucide-react"
import { cn } from "cn"

import { NoteButton, NoteList } from "@/components/note"
import { Outline } from "@/components/outline"
import { Capsule, Title } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { SectionStatus, type Doc, type Section } from "@/gen/pair/v1/pair_pb"
import { PointNotes, useSectionNotes } from "@/lib/notes"
import { useConfirm, useSectionDiff } from "@/lib/queries"
import { anchorId, errorText } from "@/lib/rpc"
import { fade, isPending, pendingPoints } from "@/lib/ui"

// 编辑器只在进入编辑态时加载, 不拖慢首屏.
const SectionEditor = lazy(() => import("@/components/section-editor").then((m) => ({ default: m.SectionEditor })))

/** SectionView 是一个区块: 大纲正文、待核对的轻高亮、确认、按需字词差异、就地编辑与未送出的意见. */
export function SectionView({
  doc,
  section: s,
  eyebrow,
  pendingOnly,
  located,
}: {
  doc: Doc
  section: Section
  // pendingOnly 只显示已确认区块中的待核对条目及其上级.
  pendingOnly?: boolean
  // located 表示从引用、搜索或链接定位到这个区块, 展开全部下级, 要找的内容不会藏在收起的细则里.
  located?: boolean
  // eyebrow 显示在标题上方, 如过目视图中的所属文档.
  eyebrow?: ReactNode
}) {
  const confirm = useConfirm()
  const [editing, setEditing] = useState(false)
  const [showDiff, setShowDiff] = useState(false)
  const target = `${doc.id}#${s.id}`
  const pending = isPending(s)
  const points = s.status === SectionStatus.CONFIRMED ? pendingPoints(s.points) : 0
  const diffable = s.status === SectionStatus.PENDING && s.confirmedHash !== ""
  const diffing = diffable && showDiff
  const notes = useSectionNotes(doc.id, s.id, s.points)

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
        <h2 className="min-w-0 truncate text-[17px] leading-6 font-semibold tracking-[-0.01em]">
          <Title text={s.title} />
        </h2>
        <AnimatePresence initial={false}>
          {pending && !editing && (
            <motion.span {...fade} className="flex">
              <Capsule tone="pending">{points > 0 ? `${points} 条待核对` : "待核对"}</Capsule>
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
            <NoteButton at={{ target }} className="size-8 [&_svg]:size-[17px]" />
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
            {diffing ? (
              <SectionDiff target={target} hash={s.hash} />
            ) : (
              <PointNotes value={notes.byPoint}>
                <Outline
                  target={target}
                  points={s.points}
                  pendingOnly={pendingOnly && points > 0}
                  expanded={located || s.status !== SectionStatus.CONFIRMED}
                />
              </PointNotes>
            )}
          </motion.div>
        )}
      </AnimatePresence>
      <NoteList notes={notes.rest} className="pt-3" />
    </motion.section>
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
