import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ArrowUpRightIcon, ChevronRightIcon } from "lucide-react"
import { cn } from "cn"

import { Markdown } from "@/components/blocks"
import { Capsule, Group, Segmented } from "@/components/kit"
import { NoteList, NoteRow } from "@/components/note"
import { Footer, Submit } from "@/components/request-parts"
import { SectionView } from "@/components/section"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import {
  InteractionState,
  SectionStatus,
  type Answer,
  type Doc,
  type Interaction,
  type ReviewOutcome,
  type ReviewSection,
  type Section,
} from "@/gen/pair/v1/pair_pb"
import { useDraft } from "@/lib/draft"
import { useSubmitKey } from "@/lib/keys"
import { DocContext, useNav } from "@/lib/nav"
import { useQueued } from "@/lib/notes"
import { useDocsById, useRespond } from "@/lib/queries"
import { outcomeLabels, splitTarget } from "@/lib/rpc"
import { fade, isPending } from "@/lib/ui"

// 审阅起点时待核对的区块, 审阅期间确认后仍留在列表中.
const startedPending = (s: ReviewSection) => s.status !== SectionStatus.CONFIRMED || s.pointCount > 0

/** ReviewView 是文档审阅: 说明置顶, 逐区块确认、就地编辑或写意见; 结束后展示结论. */
export function ReviewView({ request: r }: { request: Interaction }) {
  const { message } = r.review!
  return (
    <>
      {message && (
        <div className="mt-5 rounded-2xl bg-confirmed/[0.08] p-4">
          <Markdown text={message} />
        </div>
      )}
      {r.state === InteractionState.PENDING ? <ReviewForm request={r} /> : r.answer && <Outcomes answer={r.answer} />}
    </>
  )
}

/**
 * ReviewForm 列出审阅中的区块. 没有意见时提交即确认其中全部待核对的区块; 有意见时只送达意见, 其余区块保持原状.
 * 审阅范围内未送出的意见都随回应送达, 包括审阅开始之前写下的.
 */
function ReviewForm({ request: r }: { request: Interaction }) {
  const { sections, targets } = r.review!
  const respond = useRespond()
  const docs = useDocsById(sections.map((s) => splitTarget(s.target)[0]))
  const queued = useQueued()
  const [comment, setComment, clearComment] = useDraft(`request/${r.id}`, "")

  const items = sections.map((snapshot) => {
    const [docId, secId] = splitTarget(snapshot.target)
    const doc = docs?.get(docId)
    return { snapshot, doc, section: doc?.sections.find((s) => s.id === secId) }
  })
  const open = items.flatMap(({ snapshot: { target }, section }) => (section && isPending(section) ? [{ target, hash: section.hash }] : []))
  const pendingItems = items.filter((i) => startedPending(i.snapshot) || (i.section && isPending(i.section)))
  const filterable = pendingItems.length > 0 && pendingItems.length < items.length
  const [onlyPending, setOnlyPending] = useState(true)
  const visible = filterable && onlyPending ? pendingItems : items

  const notes = queued.filter(({ place: p }) => p && (p.section ? sections.some((s) => s.target === `${p.doc}#${p.section}`) : targets.includes(p.doc)))
  const feedback = notes.length + (comment.trim() ? 1 : 0)

  const submit = () => {
    if (!docs || respond.isPending) return
    respond.mutate(
      feedback ? { id: r.id, comment: comment.trim(), noteIds: notes.map((n) => n.id) } : { id: r.id, confirm: open },
      { onSuccess: clearComment },
    )
  }
  useSubmitKey(submit)

  return (
    <>
      {filterable && (
        <Segmented
          className="mt-5 w-fit"
          value={onlyPending ? "pending" : "all"}
          onChange={(v) => setOnlyPending(v === "pending")}
          items={[
            { value: "pending", label: "待核对", count: open.length },
            { value: "all", label: "全部", count: items.length },
          ]}
        />
      )}
      <NoteList notes={notes.filter((n) => !n.place?.section)} className="pt-4" />
      <div className="mt-4 flex flex-col gap-3">
        {docs ? (
          <AnimatePresence initial={false}>
            {visible.map((i) => (
              <Item key={i.snapshot.target} {...i} />
            ))}
          </AnimatePresence>
        ) : (
          <Skeleton className="h-36 rounded-2xl" />
        )}
      </div>
      <div className="h-6 shrink-0" />
      <Footer>
        <Textarea
          value={comment}
          rows={1}
          placeholder="添加总体意见（可选）"
          className="max-h-40 bg-card shadow-card focus-visible:shadow-none"
          onChange={(e) => setComment(e.target.value)}
        />
        <div className="mt-2.5 flex items-center gap-2">
          <Submit
            label={feedback ? "提交意见" : open.length > 0 ? "确认并通过" : "通过审阅"}
            count={feedback || open.length}
            disabled={!docs || respond.isPending}
            onClick={submit}
          />
        </div>
      </Footer>
    </>
  )
}

/** Item 是一个审阅区块, 以实时文档渲染; 区块已被删除时展示审阅起点的原文. */
function Item({ snapshot, doc, section }: { snapshot: ReviewSection; doc?: Doc; section?: Section }) {
  const { openTarget } = useNav()
  const eyebrow = (
    <button
      type="button"
      className="mb-1 flex h-4 w-fit items-center gap-0.5 text-[12px] font-medium text-primary transition-opacity hover:opacity-75"
      onClick={() => openTarget(snapshot.target)}
    >
      {doc?.title || splitTarget(snapshot.target)[0]}
      <ArrowUpRightIcon className="size-3" strokeWidth={2.4} />
    </button>
  )
  if (!doc || !section) {
    return (
      <motion.section layout="position" className="rounded-2xl bg-card p-4 shadow-card">
        {eyebrow}
        <div className="flex h-6 items-center gap-2">
          <h2 className="min-w-0 truncate text-[17px] leading-6 font-semibold tracking-[-0.01em]">{snapshot.target}</h2>
          <Capsule tone="gray">已删除</Capsule>
        </div>
        <pre className="mt-2 rounded-xl bg-fill p-3.5 font-mono text-[12.5px] whitespace-pre-wrap text-muted-foreground">{snapshot.content}</pre>
      </motion.section>
    )
  }
  return (
    <DocContext value={doc}>
      <SectionView doc={doc} section={section} eyebrow={eyebrow} />
    </DocContext>
  )
}

/** Outcomes 是已结束审阅的意见、逐区块判定与人工编辑差异. */
function Outcomes({ answer: { comment, notes, sections } }: { answer: Answer }) {
  return (
    <motion.div {...fade} className="mt-6 flex flex-col gap-6">
      {comment && (
        <Group header="总体意见">
          <p className="px-4 py-3 text-[15px] whitespace-pre-wrap">{comment}</p>
        </Group>
      )}
      {notes.length > 0 && (
        <Group header="意见">
          {notes.map((n) => (
            <NoteRow key={n.id} note={n} />
          ))}
        </Group>
      )}
      <Group header="区块结论">
        {sections.map((o) => (
          <Outcome key={o.target} outcome={o} />
        ))}
      </Group>
    </motion.div>
  )
}

const outcomeTones: Record<string, "gray" | "pending"> = { untouched: "gray", pending: "pending" }

function Outcome({ outcome: o }: { outcome: ReviewOutcome }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="flex flex-col gap-1 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <div className="flex min-h-6 items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{o.target}</span>
        <Capsule tone={outcomeTones[o.outcome] ?? "confirmed"}>{outcomeLabels[o.outcome] ?? o.outcome}</Capsule>
      </div>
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
