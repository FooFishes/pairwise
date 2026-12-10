import { useLayoutEffect, useRef, useState, type KeyboardEvent } from "react"
import { Command } from "cmdk"
import { Dialog } from "radix-ui"
import { ChevronRightIcon, FolderCheckIcon, FolderIcon, FolderPlusIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import type { Dir } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useAddProject, useDirs } from "@/lib/queries"
import { errorText } from "@/lib/rpc"
import { dialogContent, dialogItem, dialogOverlay, dialogRow } from "@/lib/ui"

/** AddProject 是「前往文件夹」式的添加项目浮层: 输入路径逐级补全, 选中已初始化的目录即登记为项目. */
export function AddProject({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className={dialogOverlay} />
        <Dialog.Content
          aria-describedby={undefined}
          onCloseAutoFocus={(e) => e.preventDefault()}
          className={dialogContent}
        >
          <Dialog.Title className="sr-only">添加项目</Dialog.Title>
          <Panel onDone={() => onOpenChange(false)} />
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

// notInitialized 判断添加失败是否因为工作树尚未初始化, 措辞来自 repo.ErrNotInitialized.
const notInitialized = (err: unknown) => errorText(err).includes("尚未初始化")

// 输入框从空白开始, 便于直接粘贴路径; 既非绝对路径也不以 ~ 开头的输入按主目录下的相对路径处理.
const resolve = (path: string) => (/^([/\\~]|[A-Za-z]:)/.test(path) ? path : `~/${path}`)

function Panel({ onDone }: { onDone: () => void }) {
  const { go } = useNav()
  const [path, setPath] = useState("")
  const [picked, setPicked] = useState("")
  // cmdk 每次输入后都会自动选中第一项; 用户用方向键或指针移动选中项之前, ↩ 添加输入的路径, 列表也不显示高亮.
  const [browsing, setBrowsing] = useState(false)
  const dirs = useDirs(resolve(path)).data ?? []
  // 目录列表随输入异步更新, 选中项不在新列表中时落到第一项.
  const selected = dirs.find((d) => d.path === picked) ?? dirs[0]
  const add = useAddProject()
  const input = useRef<HTMLInputElement>(null)

  // 进入目录后, 光标与可视区域都落在路径末尾.
  const [caret, setCaret] = useState(0)
  useLayoutEffect(() => {
    const el = input.current
    if (!el) return
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
    el.scrollLeft = el.scrollWidth
  }, [caret])

  const submit = (dir: string, init = false) => {
    if (add.isPending) return
    add.mutate({ dir, init }, {
      onSuccess: (p) => {
        onDone()
        go({ view: "project", project: p.id })
      },
    })
  }
  const enter = (d: Dir) => {
    add.reset()
    setBrowsing(false)
    setPath(d.path + (d.path.startsWith("/") ? "/" : "\\"))
    setCaret((n) => n + 1)
  }
  // ⇥ 进入选中的目录; 未浏览列表时的 ↩ 与 ⌘↩ 直接添加输入的路径, 其余按键交给列表.
  // 首次按方向键只显示已选中的第一项, 不移动选中项.
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
    if ((e.key === "ArrowDown" || e.key === "ArrowUp") && !browsing) {
      e.preventDefault()
      setBrowsing(true)
    } else if (e.key === "Tab" && !e.shiftKey) {
      e.preventDefault()
      if (selected) enter(selected)
    } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey || !browsing || !selected)) {
      e.preventDefault()
      submit(resolve(path))
    }
  }

  return (
    <>
      <Command
        loop
        vimBindings={false}
        shouldFilter={false}
        value={selected?.path ?? ""}
        onValueChange={setPicked}
        onKeyDown={onKeyDown}
      >
        <div className="flex h-14 items-center gap-3 px-4">
          <FolderPlusIcon className="size-5 shrink-0 text-muted-foreground" />
          <Command.Input
            ref={input}
            value={path}
            onValueChange={(v) => {
              add.reset()
              setBrowsing(false)
              setPath(v)
            }}
            placeholder="~/"
            spellCheck={false}
            autoCapitalize="off"
            autoCorrect="off"
            className="h-full min-w-0 flex-1 bg-transparent font-mono text-[15px] outline-none placeholder:text-tertiary"
          />
        </div>
        <Command.List onPointerMove={() => setBrowsing(true)} className="hairline-t max-h-[min(24rem,56vh)] overflow-y-auto p-1.5">
          <Command.Empty className="py-8 text-center text-[13px] text-muted-foreground">没有匹配的目录</Command.Empty>
          {dirs.map((d) => (
            <Command.Item key={d.path} value={d.path} onSelect={() => (d.initialized ? submit(d.path) : enter(d))} className={browsing ? dialogItem : dialogRow}>
              {d.initialized ? (
                <FolderCheckIcon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
              ) : (
                <FolderIcon className="size-[17px] shrink-0 text-muted-foreground group-data-[selected=true]/item:text-primary-foreground" />
              )}
              <span className="min-w-0 flex-1 truncate">{d.name}</span>
              {d.initialized ? (
                <span className="shrink-0 text-[12px] font-medium text-primary group-data-[selected=true]/item:text-primary-foreground">添加</span>
              ) : (
                <ChevronRightIcon
                  className="size-4 shrink-0 text-tertiary group-data-[selected=true]/item:text-primary-foreground/70"
                  strokeWidth={2.4}
                />
              )}
            </Command.Item>
          ))}
        </Command.List>
      </Command>
      {add.isError &&
        // 未初始化的工作树可以就地初始化, 与 pair init 相同.
        (notInitialized(add.error) ? (
          <div className="hairline-t flex items-center gap-3 px-4 py-2 text-[13px]">
            <span className="min-w-0 flex-1 text-muted-foreground">该目录尚未初始化 Pairwise</span>
            <Button size="sm" disabled={add.isPending} onClick={() => submit(add.variables.dir, true)}>
              初始化并添加
            </Button>
          </div>
        ) : (
          <p className="hairline-t px-4 py-2.5 text-[13px] whitespace-pre-line text-destructive">{errorText(add.error)}</p>
        ))}
      <div className="hairline-t flex items-center justify-end gap-3 px-4 py-2 text-[12px] text-muted-foreground">
        <span className="inline-flex items-center gap-1.5">
          <Kbd>⇥</Kbd>进入
        </span>
        <span className="inline-flex items-center gap-1.5">
          <Kbd>↩</Kbd>添加
        </span>
      </div>
    </>
  )
}
