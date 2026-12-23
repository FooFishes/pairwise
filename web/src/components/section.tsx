import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { diffWords } from "diff"
import { CheckIcon, GitCompareArrowsIcon, PencilIcon } from "lucide-react"
import { cn } from "cn"

import { NoteButton, NoteList } from "@/components/note"
import { Outline } from "@/components/outline"
import { Count, Title } from "@/components/kit"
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

/** SectionView 是一个区块: 大纲正文、待核对的圆点、确认、按需字词差异、就地编辑与未送出的意见. */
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
  // 确认的一刻显示对勾, 描边由橙转绿, 随后一起淡出; 撤销确认时立即收起.
  const [open, setOpen] = useState(isPending(s))
  const [done, setDone] = useState(false)
  if (open !== isPending(s)) {
    setOpen(!open)
    setDone(open)
  }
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
        "group/section relative scroll-mt-20 rounded-2xl bg-card p-5 shadow-card transition-shadow duration-300 ring-inset",
        done && "ring-1 ring-confirmed/45",
      )}
    >
      {eyebrow}
      {/* 标题行高度等于标题行高, 按钮上下等量溢出, 不撑高卡片的上内边距. */}
      <header className="flex h-6 items-center gap-2">
        <h2 className="min-w-0 truncate text-[17px] leading-6 font-semibold tracking-[-0.01em]">
          <Title text={s.title} />
        </h2>
        <AnimatePresence mode="popLayout" initial={false}>
          {pending && !editing && (
            <motion.span key="pending" {...fade} className="flex">
              {points > 0 ? (
                <span className="text-[12px] text-pending">
                  <Count value={points} /> 条待核对
                </span>
              ) : (
                <span role="img" aria-label="待核对" title="待核对" className="size-1.5 rounded-full bg-pending" />
              )}
            </motion.span>
          )}
          {done && !editing && <Confirmed key="done" onDone={() => setDone(false)} />}
        </AnimatePresence>
        {!editing && (
          // 悬停在区块上时出现, 静止时只有内容; 触屏没有悬停, 始终显示.
          // 「确认」排在最左: 确认后它消失, 其余图标不移位, 连续点击不会误触. 最右侧按图标笔画对齐卡片内边距.
          <div
            className={cn(
              "-my-1 -mr-2 ml-auto flex shrink-0 items-center gap-0.5 transition-opacity duration-150 [@media(hover:hover)]:opacity-0",
              "group-focus-within/section:opacity-100! group-hover/section:opacity-100! has-[[data-state=open]]:opacity-100!",
              showDiff && "opacity-100!",
            )}
          >
            <AnimatePresence initial={false}>
              {pending && (
                <motion.div {...fade} className="mr-1.5 flex">
                  <Button variant="tinted" size="sm" className="h-6 rounded-full pr-3 pl-2.5" disabled={confirm.isPending} onClick={() => confirm.mutate(target)}>
                    <CheckIcon strokeWidth={2.6} />
                    确认
                  </Button>
                </motion.div>
              )}
            </AnimatePresence>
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

/** Confirmed 是确认的一刻标题旁描出的对勾, 停留片刻后由 onDone 收起. */
function Confirmed({ onDone }: { onDone: () => void }) {
  useEffect(() => {
    const t = setTimeout(onDone, 1400)
    return () => clearTimeout(t)
    // 只在出现时计时一次.
  }, []) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <motion.span
      role="status"
      aria-label="已确认"
      initial={{ opacity: 0, scale: 0.6 }}
      animate={{ opacity: 1, scale: 1 }}
      exit={{ opacity: 0 }}
      transition={{ type: "spring", bounce: 0.35, duration: 0.4 }}
      className="flex size-5 shrink-0 items-center justify-center rounded-full bg-confirmed text-white"
    >
      <svg viewBox="0 0 12 12" className="size-3 fill-none stroke-current" strokeWidth={1.9} strokeLinecap="round" strokeLinejoin="round">
        <motion.path d="M2.6 6.4 5 8.7 9.4 3.6" initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ delay: 0.12, duration: 0.24, ease: "easeOut" }} />
      </svg>
    </motion.span>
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
