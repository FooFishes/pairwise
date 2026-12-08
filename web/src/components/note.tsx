import { useState, type ReactNode } from "react"
import { Popover } from "radix-ui"
import { MessageSquarePlusIcon } from "lucide-react"
import { toast } from "sonner"
import { cn } from "cn"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { NoteState } from "@/gen/pair/v1/pair_pb"
import type { NoteAt } from "@/lib/notes"
import { useNav } from "@/lib/nav"
import { useAddNote, useNotes, useProject } from "@/lib/queries"
import { submitOnModEnter } from "@/lib/ui"


const popover =
  "z-50 w-80 rounded-2xl bg-popover/90 p-3 shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_12px_40px_rgb(0_0_0/0.18)] backdrop-blur-2xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_12px_40px_rgb(0_0_0/0.5)]"

/** NoteForm 写下一条意见并放进队列. */
function NoteForm({ at, label, onDone }: { at: NoteAt; label?: ReactNode; onDone: () => void }) {
  const add = useAddNote()
  const { go } = useNav()
  const project = useProject()
  const [text, setText] = useState("")
  const submit = () => {
    if (!text.trim() || add.isPending) return
    add.mutate(
      { ...at, text },
      {
        onSuccess: () => {
          onDone()
          toast("已加入意见队列", { action: { label: "查看", onClick: () => go({ view: "notes", project }) } })
        },
      },
    )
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
        <Button variant="gray" size="sm" onClick={onDone}>
          取消
        </Button>
        <Button size="sm" disabled={!text.trim() || add.isPending} onClick={submit}>
          加入队列
        </Button>
      </div>
    </div>
  )
}

/** NoteButton 是条目与区块上的「写意见」按钮, 点击后在旁边弹出输入框. count 是这里还没有送出的意见数. */
export function NoteButton({ at, className }: { at: NoteAt; className?: string }) {
  const [open, setOpen] = useState(false)
  const count = useQueued(at)
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Tooltip>
        <TooltipTrigger asChild>
          <Popover.Trigger asChild>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="写意见"
              className={cn("relative", count > 0 && "text-primary", className)}
            >
              <MessageSquarePlusIcon />
              {count > 0 && (
                <span className="absolute -top-0.5 -right-0.5 min-w-3.5 rounded-full bg-primary px-1 text-[10px] leading-3.5 font-semibold text-primary-foreground tabular-nums">
                  {count}
                </span>
              )}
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

/** useQueued 数出某个位置上还没有送出的意见. */
function useQueued(at: NoteAt): number {
  const notes = useNotes().data?.notes
  if (!notes) return 0
  const [doc, rest = ""] = at.target.split("#")
  const [sec, sub = ""] = rest.split("/")
  return notes.filter((n) => {
    const p = n.place
    if (!p || n.state !== NoteState.QUEUED || p.doc !== doc || p.section !== sec) return false
    if (at.point) return p.point === at.point
    if (at.sketch) return p.sketch && p.sketchKey === [sec, sub].filter(Boolean).join("/")
    return !p.point && !p.sketch
  }).length
}
