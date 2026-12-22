import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { CheckIcon, CopyIcon, MessageSquareIcon } from "lucide-react"
import { toast } from "sonner"

import { Group } from "@/components/kit"
import { NoteRow } from "@/components/note"
import { ProjectTabs } from "@/components/project-tabs"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { NoteState } from "@/gen/pair/v1/pair_pb"
import { useDeliverNotes, useNotes } from "@/lib/queries"
import { fade } from "@/lib/ui"

/**
 * NotesView 是意见队列: 落在审阅范围内的意见随审阅的回应送达, 其余的由开发者在这里复制后送出.
 * 复制时工作台把未送出的意见整理成带位置的文字, 随后标为已送达.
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
