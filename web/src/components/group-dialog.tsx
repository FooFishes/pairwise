import { useState } from "react"
import { Dialog } from "radix-ui"
import { CheckIcon, FolderIcon, FolderMinusIcon } from "lucide-react"

import { field } from "@/components/new-doc"
import { Button } from "@/components/ui/button"
import type { DocSummary } from "@/gen/pair/v1/pair_pb"
import { groupNames } from "@/lib/graph"
import { useSetGroup } from "@/lib/queries"
import { dialogContent, dialogOverlay, dialogRow } from "@/lib/ui"

/** GroupTarget 是分组浮层要处理的内容: 移动一篇文档, 或重命名一个分组. */
export type GroupTarget = { doc: DocSummary } | { rename: string }

/** GroupDialog 是「移到分组」与「重命名分组」的浮层, target 为空时关闭. */
export function GroupDialog({ target, docs, onClose }: { target?: GroupTarget; docs: DocSummary[]; onClose: () => void }) {
  return (
    <Dialog.Root open={!!target} onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className={dialogOverlay} />
        <Dialog.Content aria-describedby={undefined} onCloseAutoFocus={(e) => e.preventDefault()} className={dialogContent}>
          <Dialog.Title className="truncate px-5 pt-4 text-[15px] font-semibold">
            {target && ("rename" in target ? "重命名分组" : `移动「${target.doc.title || target.doc.id}」`)}
          </Dialog.Title>
          {target && <Body target={target} docs={docs} onClose={onClose} />}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

function Body({ target, docs, onClose }: { target: GroupTarget; docs: DocSummary[]; onClose: () => void }) {
  const set = useSetGroup()
  const renaming = "rename" in target
  const current = renaming ? target.rename : target.doc.group
  const [name, setName] = useState(renaming ? current : "")
  const move = (group: string) => {
    const ids = renaming ? docs.filter((d) => d.group === current).map((d) => d.id) : [target.doc.id]
    set.mutate({ ids, group, renamed: renaming }, { onSuccess: onClose })
  }
  return (
    <form
      className="flex flex-col gap-3 px-5 pt-3 pb-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (name.trim()) move(name.trim())
      }}
    >
      {!renaming && (
        <div className="-mx-2.5 flex max-h-64 flex-col overflow-y-auto">
          {groupNames(docs).map((g) => (
            <button key={g} type="button" disabled={g === current} onClick={() => move(g)} className={row}>
              <FolderIcon className="size-4 text-muted-foreground" />
              <span className="min-w-0 truncate">{g}</span>
              {g === current && <CheckIcon className="ml-auto size-4 text-primary" strokeWidth={2.4} />}
            </button>
          ))}
          {current && (
            <button type="button" onClick={() => move("")} className={row}>
              <FolderMinusIcon className="size-4 text-muted-foreground" />
              移出分组
            </button>
          )}
        </div>
      )}
      <input
        autoFocus
        value={name}
        onChange={(e) => setName(e.target.value)}
        aria-label="分组名称"
        placeholder={renaming ? "分组名称" : "新的分组"}
        className={field}
      />
      <div className="mt-1 flex justify-end gap-1.5">
        <Button type="button" variant="gray" onClick={onClose}>
          取消
        </Button>
        <Button type="submit" disabled={!name.trim() || name.trim() === current || set.isPending}>
          {renaming ? "重命名" : "移动"}
        </Button>
      </div>
    </form>
  )
}

const row = `${dialogRow} w-full text-left outline-none hover:bg-fill focus-visible:bg-fill disabled:hover:bg-transparent`
