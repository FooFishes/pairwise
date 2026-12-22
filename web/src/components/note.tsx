import { useState, type ReactNode } from "react"
import { Popover } from "radix-ui"
import { AnimatePresence, motion } from "motion/react"
import { MessageSquareIcon, MessageSquarePlusIcon, XIcon } from "lucide-react"
import { cn } from "cn"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { NoteState, type Note } from "@/gen/pair/v1/pair_pb"
import { useDraft } from "@/lib/draft"
import { placeLabel, type NoteAt } from "@/lib/notes"
import { useNav } from "@/lib/nav"
import { useAddNote, useDeleteNote, useEditNote } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { clock } from "@/lib/time"
import { submitOnModEnter } from "@/lib/ui"

const popover =
  "z-50 w-80 rounded-2xl bg-popover/90 p-3 shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_12px_40px_rgb(0_0_0/0.18)] backdrop-blur-2xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_12px_40px_rgb(0_0_0/0.5)]"

/** NoteForm 写下一条意见. 没有写完就关闭时保留草稿, 在同一位置再次打开时继续. */
function NoteForm({ at, label, onDone }: { at: NoteAt; label?: ReactNode; onDone: () => void }) {
  const add = useAddNote()
  const [text, setText, clear] = useDraft(`note/${at.target}/${at.point ?? ""}/${at.sketch ? (at.num ?? 0) : ""}`, "")
  const submit = () => {
    if (!text.trim() || add.isPending) return
    add.mutate({ ...at, text }, { onSuccess: () => (clear(), onDone()) })
  }
  return (
    <div className="flex flex-col gap-2.5">
      {label && <div className="truncate px-0.5 text-[12px] text-muted-foreground">{label}</div>}
      <Textarea
        autoFocus
        rows={3}
        placeholder="意见"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={submitOnModEnter(submit)}
        className="max-h-60 text-[14px]"
      />
      <div className="flex justify-end gap-2">
        <Button variant="gray" size="sm" onClick={() => (clear(), onDone())}>
          取消
        </Button>
        <Button size="sm" disabled={!text.trim() || add.isPending} onClick={submit}>
          添加
        </Button>
      </div>
    </div>
  )
}

/** NoteButton 是条目与区块上的「写意见」按钮, 点击后在旁边弹出输入框. */
export function NoteButton({ at, className }: { at: NoteAt; className?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Tooltip>
        <TooltipTrigger asChild>
          <Popover.Trigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label="写意见" className={className}>
              <MessageSquarePlusIcon />
            </Button>
          </Popover.Trigger>
        </TooltipTrigger>
        <TooltipContent>写意见</TooltipContent>
      </Tooltip>
      <Popover.Portal>
        <Popover.Content side="bottom" align="end" sideOffset={6} className={popover} onClick={(e) => e.stopPropagation()}>
          <NoteForm at={at} onDone={() => setOpen(false)} />
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

/** NotePopover 在 anchor 旁弹出输入框, 由调用方控制开关, 用于草图中点选的元素. */
export function NotePopover({
  at,
  label,
  onClose,
  children,
}: {
  at: NoteAt | null
  label?: ReactNode
  onClose: () => void
  children: ReactNode
}) {
  return (
    <Popover.Root open={at !== null} onOpenChange={(o) => !o && onClose()}>
      <Popover.Anchor asChild>{children}</Popover.Anchor>
      <Popover.Portal>
        <Popover.Content side="bottom" align="end" sideOffset={6} className={popover}>
          {at && <NoteForm at={at} label={label} onDone={onClose} />}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

/** NoteText 是意见的文字; 未送出的意见点击后改写, 失焦或 ⌘↩ 保存, Esc 放弃. */
function NoteText({ note: n, className }: { note: Note; className?: string }) {
  const edit = useEditNote()
  const [text, setText] = useState<string | null>(null)
  const save = () => {
    if (text?.trim() && text !== n.text) edit.mutate({ id: n.id, text })
    setText(null)
  }
  if (text !== null) {
    return (
      <Textarea
        autoFocus
        rows={1}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={save}
        onKeyDown={(e) => {
          if (e.key === "Escape") setText(null)
          submitOnModEnter(save)(e)
        }}
        className={cn("-mx-1.5 -my-0.5 min-h-0 rounded-md px-1.5 py-0.5", className)}
      />
    )
  }
  const queued = n.state === NoteState.QUEUED
  return (
    <p className={cn("break-words whitespace-pre-wrap", queued && "cursor-text", className)} onClick={queued ? () => setText(n.text) : undefined}>
      {n.text}
    </p>
  )
}

/** NoteList 在意见所在的位置旁列出未送出的意见. 意见指向草图或已变化的条目时, 同时说明它原来的位置. */
export function NoteList({ notes, className }: { notes: Note[]; className?: string }) {
  const del = useDeleteNote()
  return (
    <AnimatePresence initial={false}>
      {notes.length > 0 && (
        <motion.ul
          initial={{ opacity: 0, height: 0 }}
          animate={{ opacity: 1, height: "auto" }}
          exit={{ opacity: 0, height: 0 }}
          transition={{ duration: 0.18 }}
          className="overflow-hidden"
        >
          <div className={cn("flex flex-col gap-1.5", className)}>
            {notes.map((n) => {
              const what = n.place?.sketch || !n.place?.point ? placeLabel(n.place).what : ""
              return (
                <li key={n.id} className="group/note flex items-start gap-2 rounded-lg bg-primary/[0.07] py-1.5 pr-1.5 pl-2.5 text-[14px] leading-5">
                  <MessageSquareIcon className="mt-[3px] size-3.5 shrink-0 text-primary" strokeWidth={2.2} />
                  <div className="min-w-0 flex-1">
                    {what && <div className="truncate text-[12px] leading-5 text-muted-foreground">{what}</div>}
                    <NoteText note={n} className="text-[14px] leading-5" />
                  </div>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label="删除意见"
                    className="size-5 text-muted-foreground opacity-0 transition-opacity group-hover/note:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
                    disabled={del.isPending}
                    onClick={() => del.mutate(n.id)}
                  >
                    <XIcon />
                  </Button>
                </li>
              )
            })}
          </div>
        </motion.ul>
      )}
    </AnimatePresence>
  )
}

/** NoteRow 是列表中的一条意见: 位置、写意见时的原文与文字; 未送出的意见点击文字即可改写, 悬停时可删除. */
export function NoteRow({ note: n }: { note: Note }) {
  const { go, resolve } = useNav()
  const del = useDeleteNote()
  const queued = n.state === NoteState.QUEUED
  const { where, what } = placeLabel(n.place)
  const p = n.place
  const open = () => {
    const r = p && resolve(p.section ? `${p.doc}#${p.section}` : p.doc)
    if (r) go({ ...r, kind: kindName(p!.kind) })
  }
  return (
    <motion.div
      layout="position"
      initial={{ opacity: 0, height: 0 }}
      animate={{ opacity: 1, height: "auto" }}
      exit={{ opacity: 0, height: 0 }}
      className="group/row overflow-hidden"
    >
      <div className="flex flex-col gap-1 px-4 py-3 shadow-[inset_0_-0.5px_0_var(--border)] group-last/row:shadow-none">
        <div className="flex min-w-0 items-center gap-2 text-[12px] text-muted-foreground">
          <button type="button" className="min-w-0 truncate text-left hover:text-primary" onClick={open}>
            {where}
          </button>
          <span className="ml-auto shrink-0 tabular-nums">{clock(Number(queued ? n.createdAt : n.deliveredAt))}</span>
          {queued && (
            <Button
              variant="ghost"
              size="sm"
              className="-my-1 h-5 px-1.5 text-[12px] opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
              disabled={del.isPending}
              onClick={() => del.mutate(n.id)}
            >
              删除
            </Button>
          )}
        </div>
        {what && <p className="line-clamp-2 border-l-2 border-border pl-2 text-[13px] text-muted-foreground">{what}</p>}
        <NoteText note={n} className={cn("text-[15px] leading-snug", !queued && "text-muted-foreground")} />
      </div>
    </motion.div>
  )
}
