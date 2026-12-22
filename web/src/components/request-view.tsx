import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ArrowUpRightIcon, ChevronRightIcon } from "lucide-react"
import { cn } from "cn"

import { Blocks } from "@/components/blocks"
import { Group, KindTile, LargeTitle, Title } from "@/components/kit"
import { Outline } from "@/components/outline"
import { CancelButton, Footer, Meta, StateChip, Submit } from "@/components/request-parts"
import { ReviewView } from "@/components/review-view"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { DocKind, InteractionKind, InteractionState, type Interaction } from "@/gen/pair/v1/pair_pb"
import { ChoiceContext } from "@/lib/choice"
import { useDraft } from "@/lib/draft"
import { useSubmitKey } from "@/lib/keys"
import { DocContext, useNav } from "@/lib/nav"
import { useAnswer } from "@/lib/pending"
import { useDoc, useRequests } from "@/lib/queries"
import { kindLabels, splitTarget } from "@/lib/rpc"
import { useNow } from "@/lib/time"
import { isPending, plainTitle, requestMeta } from "@/lib/ui"

/** RequestView 是单个请求: 拍板或过目, 已结束时展示结论. */
export function RequestView({ id }: { id: string }) {
  const q = useRequests()
  const now = useNow()
  const r = q.data?.find((x) => x.id === id)

  if (q.isPending) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-5 w-20" />
        <Skeleton className="h-8 w-64" />
        <Skeleton className="mt-5 h-52 rounded-2xl" />
      </div>
    )
  }
  if (!r) return <p className="py-24 text-center text-[15px] text-muted-foreground">未找到该请求</p>

  const pending = r.state === InteractionState.PENDING
  return (
    <div className="flex flex-1 flex-col">
      <LargeTitle
        eyebrow={
          <div className="flex min-h-7 items-center gap-2">
            <KindTile kind={r.kind} size={22} />
            <span className={cn("text-[13px] font-semibold", r.kind === InteractionKind.ASK ? "text-primary" : "text-confirmed")}>
              {kindLabels[r.kind]}
            </span>
            <AnimatePresence initial={false}>
              {!pending && (
                <motion.span initial={{ opacity: 0, scale: 0.9 }} animate={{ opacity: 1, scale: 1 }}>
                  <StateChip request={r} />
                </motion.span>
              )}
            </AnimatePresence>
            {pending && <Cancel request={r} />}
          </div>
        }
        title={<Title text={r.title} />}
        subtitle={<Meta items={[...requestMeta(r, now), ["编号", r.id]]} className="mt-1" />}
      />
      {r.kind === InteractionKind.ASK ? <AskView key={r.id} request={r} /> : <ReviewView key={r.id} request={r} />}
    </div>
  )
}

function Cancel({ request }: { request: Interaction }) {
  const { answer, busy } = useAnswer(request)
  return <CancelButton className="ml-auto" disabled={busy} onConfirm={() => answer({ cancel: true })} />
}

function AskView({ request: r }: { request: Interaction }) {
  const card = r.ask!
  const { answer, busy } = useAnswer(r)
  const pending = r.state === InteractionState.PENDING
  const [draft, setDraft, clearDraft] = useDraft(`request/${r.id}`, { picks: [] as string[], replying: false, text: "" })
  const { picks, replying, text } = draft
  const picked = card.options
    .filter((o) => picks.includes(o.id))
    .map((o) => `「${plainTitle(o.title)}」`)
    .join("")
  const ready = replying ? text.trim() !== "" : picks.length > 0

  const submit = () => {
    if (ready) answer(replying ? { reply: text.trim() } : { picks, note: text.trim() }, clearDraft)
  }
  useSubmitKey(submit)

  return (
    <>
      <AnimatePresence initial={false}>{!pending && <AskOutcome request={r} />}</AnimatePresence>
      <ChoiceContext
        value={{
          options: card.options,
          defaultOption: card.defaultOption,
          multiple: card.multiple,
          picked: pending ? picks : (r.answer?.picks.map((p) => p.id) ?? []),
          onPick: pending
            ? (id) =>
                setDraft({
                  picks: !card.multiple ? [id] : picks.includes(id) ? picks.filter((p) => p !== id) : [...picks, id],
                  replying: false,
                  text,
                })
            : undefined,
        }}
      >
        <DocContext value={null}>
          <Blocks
            blocks={card.blocks}
            className={cn(
              "mt-5 rounded-2xl bg-card px-4 py-4 shadow-card",
              pending && replying && "[&_[data-choices]]:opacity-45",
            )}
          />
        </DocContext>
      </ChoiceContext>
      {card.targets.length > 0 && <Targets targets={card.targets} />}
      <div className="h-6 shrink-0" />
      <AnimatePresence initial={false}>
        {pending && (
          <Footer>
            <Textarea
              value={text}
              rows={1}
              placeholder={replying ? "输入自定义回复…" : picked ? `为${picked}添加备注（可选）` : "添加备注（可选）"}
              className="max-h-40 bg-card shadow-card focus-visible:shadow-none"
              onChange={(e) => setDraft({ ...draft, text: e.target.value })}
            />
            <div className="mt-2.5 flex items-center gap-1">
              <Button variant="plain" className="-ml-2.5 px-2.5" disabled={busy} onClick={() => answer({ skip: true }, clearDraft)}>
                {card.defaultOption ? "使用默认方案" : "暂不决定"}
              </Button>
              <Button
                variant="plain"
                aria-pressed={replying}
                className="px-2.5 aria-pressed:bg-primary/12"
                onClick={() => setDraft({ picks: [], replying: !replying, text })}
              >
                自定义回复
              </Button>
              <Submit
                label={replying ? "发送回复" : picks.length > 1 ? "选择" : picked ? `选择${picked}` : "确认选择"}
                count={picks.length > 1 ? picks.length : 0}
                disabled={!ready || busy}
                onClick={submit}
              />
            </div>
          </Footer>
        )}
      </AnimatePresence>
    </>
  )
}

/** AskOutcome 是已结束的拍板请求的结论. */
function AskOutcome({ request: r }: { request: Interaction }) {
  const a = r.answer
  const card = r.ask!
  const def = card.options.find((o) => o.id === card.defaultOption)
  let lines: [string, string][] = []
  if (r.state === InteractionState.SKIPPED) lines = def ? [["默认方案", plainTitle(def.title)]] : []
  else if (a?.picks.length) lines = [["所选方案", a.picks.map((p) => plainTitle(p.title || p.id)).join("\n")], ...(a.note ? [["备注", a.note] as [string, string]] : [])]
  else if (a?.reply) lines = [["自定义回复", a.reply]]
  if (lines.length === 0) return null
  return (
    <motion.dl
      initial={{ opacity: 0, height: 0 }}
      animate={{ opacity: 1, height: "auto" }}
      className="mt-5 grid grid-cols-[auto_minmax(0,1fr)] overflow-hidden rounded-2xl bg-card text-[15px] shadow-card"
    >
      {lines.map(([k, v]) => (
        <div key={k} className="col-span-2 grid grid-cols-subgrid gap-x-4 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
          <dt className="text-muted-foreground">{k}</dt>
          <dd className="font-medium whitespace-pre-wrap">{v}</dd>
        </div>
      ))}
    </motion.dl>
  )
}

/** Targets 列出决策影响的区块, 展开后以富视觉组件预览其实时内容. */
function Targets({ targets }: { targets: string[] }) {
  return (
    <Group header="关联区块" className="mt-6">
      {targets.map((t) => (
        <Target key={t} target={t} />
      ))}
    </Group>
  )
}

function Target({ target }: { target: string }) {
  const { docs, openTarget } = useNav()
  const [docId, secId] = splitTarget(target)
  const summary = docs.find((d) => d.id === docId)
  const q = useDoc(summary?.kind ?? DocKind.MODULE, docId, !!summary)
  const section = q.data?.sections.find((s) => s.id === secId)
  const [open, setOpen] = useState(false)

  // 行与行之间的发丝线画在整行 (含展开的预览) 底部, 最后一行不画.
  return (
    <div className="group/row shadow-[inset_0_-0.5px_0_var(--border)] last:shadow-none">
      <button
        type="button"
        aria-expanded={open}
        disabled={!section}
        onClick={() => setOpen((v) => !v)}
        className="flex min-h-12 w-full cursor-default items-center gap-2 py-2 pr-2.5 pl-4 text-left outline-none focus-visible:bg-fill"
      >
        <span className="min-w-0 truncate text-[15px]">{section?.title ?? target}</span>
        {section && isPending(section) && <span className="size-2 shrink-0 rounded-full bg-pending" />}
        <span className="ml-auto min-w-0 truncate pl-2 font-mono text-[12px] text-muted-foreground">{target}</span>
        {/* chevron 笔画在图标盒内右侧留有 6px, pr-2.5 让笔画右缘落在 16px 内边距上. */}
        <ChevronRightIcon
          className={cn("size-4 shrink-0 text-tertiary transition-transform duration-200", open && "rotate-90", !section && "invisible")}
          strokeWidth={2.4}
        />
      </button>
      <AnimatePresence initial={false}>
        {open && section && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            className="overflow-hidden"
          >
            <DocContext value={q.data!}>
              <div className="flex flex-col px-4 pb-4">
                <Outline target={target} points={section.points} />
                <Button variant="plain" size="sm" className="-mb-1.5 -ml-2.5 mt-2 w-fit" onClick={() => openTarget(target)}>
                  在文档中打开
                  <ArrowUpRightIcon strokeWidth={2.4} />
                </Button>
              </div>
            </DocContext>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
