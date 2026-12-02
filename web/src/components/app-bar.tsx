import { useEffect, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Command } from "cmdk"
import { Dialog } from "radix-ui"
import { CheckIcon, ChevronDownIcon, CopyIcon, FileTextIcon, InboxIcon, SearchIcon, WorkflowIcon } from "lucide-react"
import { cn } from "cn"

import { DocKind, type DocSummary } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { usePending, useStatus } from "@/lib/queries"
import { kindName } from "@/lib/rpc"

const groups = [
  [DocKind.MODULE, "模块", FileTextIcon],
  [DocKind.FLOW, "流程", WorkflowIcon],
] as const

const needsReview = (d: DocSummary) => d.pendingCount + d.assumptionCount > 0

/** AppBar 是半透明材质的顶栏: 左侧文档切换器, 右侧等待列表入口. */
export function AppBar({ connected }: { connected: boolean }) {
  const { route, go } = useNav()
  const pending = usePending()
  const active = route?.view === "waiting"

  return (
    <header className="material hairline-b z-20 shrink-0">
      <div className="mx-auto flex h-[52px] w-full max-w-[44rem] items-center gap-2 px-4">
        <DocSwitcher />
        <button
          type="button"
          aria-pressed={active}
          onClick={() => go({ view: "waiting" })}
          className={cn(
            "ml-auto inline-flex h-8 items-center gap-1.5 rounded-full pr-3 pl-[10.5px] text-[14px] font-medium transition-colors duration-200 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40",
            pending.length > 0
              ? "bg-primary/12 pr-1.5 text-primary hover:bg-primary/18"
              : cn("bg-fill hover:bg-muted", active ? "text-foreground" : "text-muted-foreground hover:text-foreground"),
          )}
        >
          <InboxIcon className="size-[17px]" />
          待回应
          <AnimatePresence initial={false} mode="popLayout">
            {pending.length > 0 && (
              <motion.span
                key={pending.length}
                initial={{ scale: 0.5, opacity: 0 }}
                animate={{ scale: 1, opacity: 1 }}
                exit={{ scale: 0.5, opacity: 0 }}
                transition={{ type: "spring", bounce: 0.4, duration: 0.4 }}
                className="min-w-5 rounded-full bg-primary px-1.5 text-center text-[12px] leading-5 font-semibold text-primary-foreground tabular-nums"
              >
                {pending.length}
              </motion.span>
            )}
          </AnimatePresence>
        </button>
      </div>
      <AnimatePresence initial={false}>{!connected && <Disconnected />}</AnimatePresence>
    </header>
  )
}

/** Disconnected 在连接断开时提示重新打开工作台的命令. */
function Disconnected() {
  const [copied, setCopied] = useState(false)
  const cmd = "pair serve --open"
  return (
    <motion.div
      initial={{ height: 0, opacity: 0 }}
      animate={{ height: "auto", opacity: 1 }}
      exit={{ height: 0, opacity: 0 }}
      className="overflow-hidden"
    >
      <div className="mx-auto flex w-full max-w-[44rem] items-center gap-2 px-4 pb-2.5">
        <span className="size-2 shrink-0 animate-pulse rounded-full bg-destructive" />
        <span className="text-[13px] text-muted-foreground">连接已断开，正在重连…</span>
        <button
          type="button"
          aria-label={copied ? "已复制命令" : "复制重新打开工作台的命令"}
          title={copied ? "已复制" : "复制命令"}
          className="ml-auto inline-flex h-7 items-center gap-1.5 rounded-full bg-fill px-3 font-mono text-[12px] transition-colors hover:bg-muted"
          onClick={() => {
            void navigator.clipboard.writeText(cmd)
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
          }}
        >
          {cmd}
          {copied ? <CheckIcon className="size-3.5 text-confirmed" /> : <CopyIcon className="size-3.5 text-muted-foreground" />}
        </button>
      </div>
    </motion.div>
  )
}

/** DocSwitcher 是 Spotlight 式的文档切换: ⌘K 打开, 按模块与流程分组, 有待核对内容的文档带橙色提示点. */
function DocSwitcher() {
  const { route, go, docs } = useNav()
  const status = useStatus()
  const [open, setOpen] = useState(false)
  const current = route?.view === "doc" ? docs.find((d) => d.id === route.id && kindName(d.kind) === route.kind) : undefined

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "k" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        setOpen((o) => !o)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger asChild>
        <button
          type="button"
          className="-ml-2 inline-flex h-8 min-w-0 items-center gap-1 rounded-lg px-2 text-[15px] font-semibold transition-colors outline-none hover:bg-fill focus-visible:ring-[3px] focus-visible:ring-ring/40"
        >
          <span className={cn("truncate", !current && "text-muted-foreground")}>{current ? current.title || current.id : "文档"}</span>
          <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground" strokeWidth={2.4} />
        </button>
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-black/20 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 dark:bg-black/50" />
        <Dialog.Content
          aria-describedby={undefined}
          // 选中后视图已切换, 焦点不回到切换器按钮, 免得留下焦点环.
          onCloseAutoFocus={(e) => e.preventDefault()}
          className="fixed top-[12vh] left-1/2 z-50 w-[min(36rem,calc(100%-1.5rem))] -translate-x-1/2 overflow-hidden rounded-2xl bg-popover/80 shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_24px_60px_rgb(0_0_0/0.22)] backdrop-blur-2xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.98] data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_24px_60px_rgb(0_0_0/0.6)]"
        >
          <Dialog.Title className="sr-only">切换文档</Dialog.Title>
          <Command loop>
            <div className="flex h-14 items-center gap-3 px-4">
              <SearchIcon className="size-5 shrink-0 text-muted-foreground" />
              <Command.Input
                placeholder="搜索文档"
                className="h-full min-w-0 flex-1 bg-transparent text-[20px] font-light outline-none placeholder:text-tertiary"
              />
            </div>
            <Command.List className="hairline-t max-h-[min(24rem,56vh)] overflow-y-auto p-1.5">
              <Command.Empty className="py-8 text-center text-[13px] text-muted-foreground">未找到匹配的文档</Command.Empty>
              {groups.map(([kind, label, Icon]) => {
                const list = docs.filter((d) => d.kind === kind)
                if (list.length === 0) return null
                return (
                  <Command.Group
                    key={kind}
                    heading={label}
                    className="[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-[12px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
                  >
                    {list.map((d) => (
                      <Command.Item
                        key={d.id}
                        value={`${kindName(d.kind)}/${d.id}`}
                        keywords={[d.title, d.id, d.path]}
                        onSelect={() => {
                          setOpen(false)
                          go({ view: "doc", kind: kindName(d.kind), id: d.id })
                        }}
                        className="group/item flex h-10 cursor-default items-center gap-2.5 rounded-lg px-2.5 text-[14px] data-[selected=true]:bg-primary data-[selected=true]:text-primary-foreground"
                      >
                        <Icon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                        <span className="min-w-0 truncate">{d.title || d.id}</span>
                        <span className="min-w-0 flex-1 truncate text-[13px] text-muted-foreground group-data-[selected=true]/item:text-primary-foreground/70">
                          {d.id}
                        </span>
                        {needsReview(d) && (
                          <span
                            aria-label="包含待核对内容"
                            className="size-2 shrink-0 rounded-full bg-pending group-data-[selected=true]/item:bg-primary-foreground"
                          />
                        )}
                      </Command.Item>
                    ))}
                  </Command.Group>
                )
              })}
            </Command.List>
          </Command>
          {status.data && (
            <div className="hairline-t flex items-center gap-2 px-4 py-2 text-[12px] text-muted-foreground">
              <span className="font-medium text-foreground/80">{status.data.root.split("/").pop()}</span>
              <span className="h-3 w-px bg-border" />
              <span>{status.data.branch}</span>
              <span className="ml-auto">⌘K</span>
            </div>
          )}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
