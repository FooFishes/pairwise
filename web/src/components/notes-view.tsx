import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { CheckIcon, CopyIcon, MessageSquareIcon } from "lucide-react"
import { toast } from "sonner"
import { cn } from "cn"

import { Group } from "@/components/kit"
import { ProjectTabs } from "@/components/project-tabs"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { NoteState, type Note } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { placeLabel } from "@/lib/notes"
import { useDeleteNote, useDeliverNotes, useEditNote, useNotes } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { clock } from "@/lib/time"
import { fade, submitOnModEnter } from "@/lib/ui"

/**
 * NotesView 是意见队列: 开发者写下的意见先留在这里, 由开发者决定何时送出.
 * 目前的送出方式是复制: 工作台把未送出的意见整理成带位置的文字, 复制后标为已送达.
 */
export function NotesView() {
  const q = useNotes()
  const deliver = useDeliverNotes()
  const [copied, setCopied] = useState(false)
  const notes = q.data?.notes ?? []
  const queued = notes.filter((n) => n.state === NoteState.QUEUED)
  const delivered = notes.filter((n) => n.state === NoteState.DELIVERED)

  const copy = async () => {
    const data = q.data
    if (!data?.text) return
    try {
      await navigator.clipboard.writeText(data.text)
    } catch {
      toast.error("无法写入剪贴板")
      return
    }
    deliver.mutate(data.textIds, {
      onSuccess: () => {
        setCopied(true)
        setTimeout(() => setCopied(false), 1500)
        toast.success(`已复制 ${data.textIds.length} 条意见，粘贴给 Agent 即可`)
      },
    })
  }

  return (
    <div className="flex flex-col">
      <ProjectTabs tab="notes" />
      {q.isPending ? (
        <Skeleton className="mt-6 h-32 rounded-2xl" />
      ) : (
        <AnimatePresence initial={false} mode="popLayout">
          {queued.length === 0 ? (
            <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
              <MessageSquareIcon className="size-10 text-tertiary" strokeWidth={1.4} />
              <p className="text-[15px]">没有未送出的意见</p>
            </motion.div>
          ) : (
            <motion.div key="list" {...fade} className="mt-6">
              <Group
                header={
                  <>
                    <span>未送出</span>
                    <Button variant="plain" size="sm" className="-my-1 ml-auto" disabled={deliver.isPending} onClick={() => void copy()}>
                      {copied ? <CheckIcon /> : <CopyIcon />}
                      复制
                    </Button>
                  </>
                }
              >
                <AnimatePresence initial={false}>
                  {queued.map((n) => (
                    <NoteRow key={n.id} note={n} />
                  ))}
                </AnimatePresence>
              </Group>
            </motion.div>
          )}
        </AnimatePresence>
      )}
      {delivered.length > 0 && (
        <Group header="已送达" className="mt-8">
          {delivered.slice(0, 20).map((n) => (
            <NoteRow key={n.id} note={n} />
          ))}
        </Group>
      )}
    </div>
  )
}

/** NoteRow 是一条意见: 位置、意见文字; 未送出的意见点击文字即可改写, 悬停时可删除. */
function NoteRow({ note: n }: { note: Note }) {
  const { go, resolve } = useNav()
  const edit = useEditNote()
  const del = useDeleteNote()
  const [editing, setEditing] = useState(false)
  const [text, setText] = useState(n.text)
  const queued = n.state === NoteState.QUEUED
  const { where, what } = placeLabel(n.place)
  const p = n.place
  const open = () => {
    const r = p && resolve(p.section ? `${p.doc}#${p.section}` : p.doc)
    if (r) go({ ...r, kind: kindName(p!.kind) })
  }
  const save = () => {
    setEditing(false)
    if (text.trim() && text !== n.text) edit.mutate({ id: n.id, text })
    else setText(n.text)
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
          <span className="ml-auto shrink-0 tabular-nums">
            {queued ? clock(Number(n.createdAt)) : `已送达 · ${clock(Number(n.deliveredAt))}`}
          </span>
          {queued && (
            <Button
              variant="ghost"
              size="sm"
              className="-my-1 h-5 px-1.5 text-[12px] opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100"
              disabled={del.isPending}
              onClick={() => del.mutate(n.id)}
            >
              删除
            </Button>
          )}
        </div>
        {what && <p className="line-clamp-2 border-l-2 border-border pl-2 text-[13px] text-muted-foreground">{what}</p>}
        {editing ? (
          <Textarea
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
            onBlur={save}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                setText(n.text)
                setEditing(false)
              }
              submitOnModEnter(save)(e)
            }}
            className="-mx-1 mt-0.5 px-1 py-0.5 text-[15px]"
          />
        ) : (
          <p
            className={cn("text-[15px] leading-snug whitespace-pre-wrap", queued ? "cursor-text" : "text-muted-foreground")}
            onClick={queued ? () => setEditing(true) : undefined}
          >
            {n.text}
          </p>
        )}
      </div>
    </motion.div>
  )
}
