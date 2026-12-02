import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ArrowUpRightIcon, ChevronRightIcon, MessageSquarePlusIcon } from "lucide-react"
import { cn } from "cn"

import { Markdown } from "@/components/blocks"
import { Capsule, Group, Segmented } from "@/components/kit"
import { Footer } from "@/components/request-parts"
import { Assumptions, SectionView } from "@/components/section"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import {
  DocKind,
  InteractionState,
  SectionStatus,
  type Interaction,
  type ReviewOutcome,
  type ReviewSection,
} from "@/gen/pair/v1/pair_pb"
import { DocContext, useNav } from "@/lib/nav"
import { useDoc, useRespond } from "@/lib/queries"
import { outcomeLabels, splitTarget } from "@/lib/rpc"
import { fade, submitOnModEnter } from "@/lib/ui"

// 过目起点时待核对的区块, 过目期间确认后仍留在列表中, 便于继续附意见.
const startedPending = (s: ReviewSection) => s.status !== SectionStatus.CONFIRMED || s.assumptions.length > 0

/** ReviewView 是文档过目: 说明置顶, 逐区块确认、就地编辑或附意见, 底部「通过 / 继续」一次性带回. */
export function ReviewView({ request: r }: { request: Interaction }) {
  const spec = r.review!
  const respond = useRespond()
  const pending = r.state === InteractionState.PENDING
  const pendingCount = spec.sections.filter(startedPending).length
  const [onlyPending, setOnlyPending] = useState(pendingCount > 0 && pendingCount < spec.sections.length)
  const [notes, setNotes] = useState<Record<string, string>>({})
  const [comment, setComment] = useState("")
  const visible = spec.sections.filter((s) => !onlyPending || startedPending(s))
  const hasFeedback = comment.trim() !== "" || Object.values(notes).some((n) => n.trim() !== "")

  const submit = () => {
    if (respond.isPending) return
    respond.mutate({
      id: r.id,
      comment: comment.trim(),
      sectionNotes: Object.entries(notes)
        .filter(([, note]) => note.trim() !== "")
        .map(([target, note]) => ({ target, note: note.trim() })),
    })
  }

  return (
    <>
      {spec.message && (
        <div className="mt-5 rounded-2xl bg-confirmed/[0.08] p-4">
          <Markdown text={spec.message} />
        </div>
      )}
      {!pending && r.answer && <Outcomes outcomes={r.answer.sections} comment={r.answer.comment} />}
      {pending && (
        <>
          {pendingCount > 0 && pendingCount < spec.sections.length && (
            <Segmented
              className="mt-5 w-fit"
              value={onlyPending ? "pending" : "all"}
              onChange={(v) => setOnlyPending(v === "pending")}
              items={[
                { value: "pending", label: "待核对", count: pendingCount },
                { value: "all", label: "全部", count: spec.sections.length },
              ]}
            />
          )}
          <div className="mt-4 flex flex-col gap-3">
            <AnimatePresence initial={false}>
              {visible.map((s) => (
                <Item
                  key={s.target}
                  snapshot={s}
                  note={notes[s.target] ?? ""}
                  setNote={(note) => setNotes((n) => ({ ...n, [s.target]: note }))}
                />
              ))}
            </AnimatePresence>
          </div>
        </>
      )}
      <div className="h-6 shrink-0" />
      <AnimatePresence initial={false}>
        {pending && (
          <Footer>
            <Textarea
              value={comment}
              rows={1}
              placeholder="添加总体意见（可选）"
              className="max-h-40 bg-card shadow-card focus-visible:shadow-none"
              onChange={(e) => setComment(e.target.value)}
              onKeyDown={submitOnModEnter(submit)}
            />
            <div className="mt-2.5 flex items-center justify-end gap-2">
              <Kbd className="hidden sm:inline-flex">⌘↩</Kbd>
              <Button size="lg" disabled={respond.isPending} onClick={submit}>
                {hasFeedback ? "提交意见" : "通过审阅"}
              </Button>
            </div>
          </Footer>
        )}
      </AnimatePresence>
    </>
  )
}

/** Item 是一个过目区块: 以实时文档渲染, 可确认、就地编辑并附意见; 区块已被删除时展示过目起点的快照. */
function Item({ snapshot, note, setNote }: { snapshot: ReviewSection; note: string; setNote: (v: string) => void }) {
  const { docs, openTarget } = useNav()
  const [docId, secId] = splitTarget(snapshot.target)
  const summary = docs.find((d) => d.id === docId)
  const q = useDoc(summary?.kind ?? DocKind.MODULE, docId, !!summary)
  const section = q.data?.sections.find((s) => s.id === secId)
  const [noting, setNoting] = useState(note !== "")

  const eyebrow = (
    <button
      type="button"
      className="mb-1 flex h-4 w-fit items-center gap-0.5 text-[12px] font-medium text-primary transition-opacity hover:opacity-75"
      onClick={() => openTarget(snapshot.target)}
    >
      {summary?.title || docId}
      <ArrowUpRightIcon className="size-3" strokeWidth={2.4} />
    </button>
  )

  // 意见输入框一经打开就保持展开, 避免失焦时收起丢失位置.
  const noteField = (
    <div className="mt-3 flex flex-col">
      {noting ? (
        <motion.div initial={{ opacity: 0, y: -2 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.15 }}>
          <Textarea
            autoFocus
            value={note}
            rows={1}
            placeholder="输入针对该区块的意见…"
            onChange={(e) => setNote(e.target.value)}
          />
        </motion.div>
      ) : (
        <Button variant="plain" size="sm" className="-mb-1.5 -ml-2.5 w-fit" onClick={() => setNoting(true)}>
          <MessageSquarePlusIcon />
          添加意见
        </Button>
      )}
    </div>
  )

  if (q.isPending && summary) return <Skeleton className="h-36 rounded-2xl" />
  if (!section || !q.data) {
    return (
      <motion.section layout="position" className="rounded-2xl bg-card p-4 shadow-card">
        {eyebrow}
        <div className="flex h-6 items-center gap-2">
          <h2 className="min-w-0 truncate text-[17px] leading-6 font-semibold tracking-[-0.01em]">{snapshot.target}</h2>
          <Capsule tone="gray">已删除</Capsule>
        </div>
        <pre className="mt-2 rounded-xl bg-fill p-3.5 font-mono text-[12.5px] whitespace-pre-wrap text-muted-foreground">{snapshot.content}</pre>
        {snapshot.assumptions.length > 0 && <Assumptions items={snapshot.assumptions.map((a) => a.text)} />}
        {noteField}
      </motion.section>
    )
  }
  return (
    <DocContext value={q.data}>
      <SectionView doc={q.data} section={section} eyebrow={eyebrow}>
        {noteField}
      </SectionView>
    </DocContext>
  )
}

/** Outcomes 是已结束过目的逐区块判定、意见与人工编辑差异. */
function Outcomes({ outcomes, comment }: { outcomes: ReviewOutcome[]; comment: string }) {
  return (
    <motion.div {...fade} className="mt-6 flex flex-col gap-6">
      {comment && (
        <Group header="总体意见">
          <p className="px-4 py-3 text-[15px] whitespace-pre-wrap">{comment}</p>
        </Group>
      )}
      <Group header="区块结论">
        {outcomes.map((o) => (
          <Outcome key={o.target} outcome={o} />
        ))}
      </Group>
    </motion.div>
  )
}

function Outcome({ outcome: o }: { outcome: ReviewOutcome }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="flex flex-col gap-1 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <div className="flex min-h-6 items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{o.target}</span>
        <Capsule tone={o.outcome === "untouched" ? "gray" : "confirmed"}>{outcomeLabels[o.outcome] ?? o.outcome}</Capsule>
      </div>
      {o.note && <p className="text-[14px] whitespace-pre-wrap">{o.note}</p>}
      {o.diff && (
        <>
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            className="flex w-fit items-center gap-0.5 text-[13px] text-primary transition-opacity hover:opacity-75"
          >
            {open ? "收起改动" : "查看改动"}
            <ChevronRightIcon className={cn("size-3.5 transition-transform duration-200", open && "rotate-90")} strokeWidth={2.4} />
          </button>
          <AnimatePresence initial={false}>
            {open && (
              <motion.pre
                initial={{ height: 0, opacity: 0 }}
                animate={{ height: "auto", opacity: 1 }}
                exit={{ height: 0, opacity: 0 }}
                className="overflow-x-auto rounded-xl bg-fill font-mono text-[12px] leading-relaxed"
              >
                <div className="px-3.5 py-3">
                  {o.diff.split("\n").map((line, i) => (
                    <div
                      key={i}
                      className={cn(
                        line.startsWith("+") && !line.startsWith("+++") && "text-confirmed",
                        line.startsWith("-") && !line.startsWith("---") && "text-destructive",
                      )}
                    >
                      {line || " "}
                    </div>
                  ))}
                </div>
              </motion.pre>
            )}
          </AnimatePresence>
        </>
      )}
    </div>
  )
}
