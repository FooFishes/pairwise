import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Dialog } from "radix-ui"

import { Segmented } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { useNav } from "@/lib/nav"
import { useCreateDoc, useProject } from "@/lib/queries"
import { errorText } from "@/lib/rpc"
import { dialogContent, dialogOverlay } from "@/lib/ui"

/** NewDoc 是新建文档的浮层: 选择模块或流程, 填写 ID 与标题, 新建骨架文档后进入该文档. */
export function NewDoc({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className={dialogOverlay} />
        <Dialog.Content
          aria-describedby={undefined}
          // 打开后焦点落在标题输入框, 而不是排在前面的分段控件.
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            ;(e.currentTarget as HTMLElement).querySelector("input")?.focus()
          }}
          onCloseAutoFocus={(e) => e.preventDefault()}
          className={dialogContent}
        >
          <Dialog.Title className="px-5 pt-4 text-[15px] font-semibold">新建文档</Dialog.Title>
          <Form onDone={() => onOpenChange(false)} />
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

export const field =
  "h-9 w-full rounded-lg bg-fill px-3 text-[14px] outline-none transition-shadow placeholder:text-tertiary focus-visible:ring-[3px] focus-visible:ring-ring/30"

function Form({ onDone }: { onDone: () => void }) {
  const { go } = useNav()
  const project = useProject()
  const create = useCreateDoc()
  const [kind, setKind] = useState<"module" | "flow">("module")
  const [id, setId] = useState("")
  const [title, setTitle] = useState("")
  const submit = () => {
    if (!id.trim() || create.isPending) return
    create.mutate(
      { kind, id: id.trim(), title: title.trim() },
      {
        onSuccess: (r) => {
          onDone()
          go({ view: "doc", project, kind, id: r.docId })
        },
      },
    )
  }
  return (
    <form
      className="flex flex-col gap-3 px-5 pt-3 pb-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <Segmented
        value={kind}
        onChange={setKind}
        className="self-start"
        items={[
          { value: "module", label: "模块" },
          { value: "flow", label: "流程" },
        ]}
      />
      <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="标题" className={field} />
      <input
        value={id}
        onChange={(e) => {
          create.reset()
          setId(e.target.value)
        }}
        placeholder="ID，如 checkout"
        spellCheck={false}
        className={`${field} font-mono text-[13px]`}
      />
      <AnimatePresence initial={false}>
        {create.error && (
          <motion.p
            initial={{ opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: "auto" }}
            exit={{ opacity: 0, height: 0 }}
            role="alert"
            className="text-[13px] text-destructive"
          >
            {errorText(create.error).split("\n")[0]}
          </motion.p>
        )}
      </AnimatePresence>
      <div className="mt-1 flex justify-end gap-1.5">
        <Button type="button" variant="gray" onClick={onDone}>
          取消
        </Button>
        <Button type="submit" disabled={!id.trim() || create.isPending}>
          新建
        </Button>
      </div>
    </form>
  )
}
