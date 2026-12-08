import { useEffect, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Command } from "cmdk"
import { Dialog } from "radix-ui"
import {
  CheckIcon,
  ChevronDownIcon,
  CopyIcon,
  FileTextIcon,
  FolderIcon,
  InboxIcon,
  LayoutGridIcon,
  MessageSquareIcon,
  SearchIcon,
  WorkflowIcon,
} from "lucide-react"
import { cn } from "cn"

import { PathText } from "@/components/kit"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DocKind, NoteState, type DocSummary } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useNotes, usePending, useProject, useProjects, useStatus } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { dialogContent, dialogHeading, dialogItem, dialogOverlay } from "@/lib/ui"

const groups = [
  [DocKind.MODULE, "模块", FileTextIcon],
  [DocKind.FLOW, "流程", WorkflowIcon],
] as const

const needsReview = (d: DocSummary) => d.pendingCount + d.pointCount > 0

/** AppBar 是半透明材质的顶栏: 左侧项目总览入口与切换器, 右侧意见队列 (有未送出的意见时) 与等待列表入口. */
export function AppBar({ connected }: { connected: boolean }) {
  const { route, go } = useNav()
  const pending = usePending()
  const home = route.view === "home"
  const waiting = route.view === "waiting"

  return (
    <header className="material hairline-b z-20 shrink-0">
      <div className="mx-auto flex h-[52px] w-full max-w-[44rem] items-center gap-1 px-4">
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              aria-label="全部项目"
              aria-pressed={home}
              onClick={() => go({ view: "home" })}
              className={cn(
                "-ml-2 inline-flex size-8 shrink-0 items-center justify-center rounded-lg transition-colors outline-none hover:bg-fill focus-visible:ring-[3px] focus-visible:ring-ring/40",
                home ? "text-foreground" : "text-muted-foreground hover:text-foreground",
              )}
            >
              <LayoutGridIcon className="size-[17px]" />
            </button>
          </TooltipTrigger>
          <TooltipContent>全部项目</TooltipContent>
        </Tooltip>
        <Switcher />
        <NotesButton />
        <button
          type="button"
          aria-pressed={waiting}
          onClick={() => go({ view: "waiting" })}
          className={cn(
            "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full pr-3 pl-[10.5px] text-[14px] font-medium transition-colors duration-200 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40",
            pending.length > 0
              ? "bg-primary/12 pr-1.5 text-primary hover:bg-primary/18"
              : cn("bg-fill hover:bg-muted", waiting ? "text-foreground" : "text-muted-foreground hover:text-foreground"),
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

/** NotesButton 在当前项目有未送出的意见时出现, 打开意见队列. */
function NotesButton() {
  const { route, go } = useNav()
  const project = useProject()
  const queued = useNotes().data?.notes.filter((n) => n.state === NoteState.QUEUED).length ?? 0
  return (
    <div className="ml-auto flex items-center">
      <AnimatePresence initial={false}>
        {project && queued > 0 && route.view !== "notes" && (
          <motion.button
            type="button"
            initial={{ opacity: 0, scale: 0.9 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={{ opacity: 0, scale: 0.9 }}
            aria-label={`${queued} 条未送出的意见`}
            onClick={() => go({ view: "notes", project })}
            className="mr-1.5 inline-flex h-8 items-center gap-1.5 rounded-full bg-fill pr-3 pl-[10.5px] text-[14px] font-medium text-muted-foreground transition-colors outline-none hover:bg-muted hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40"
          >
            <MessageSquareIcon className="size-[17px]" />
            <span className="tabular-nums">{queued}</span>
          </motion.button>
        )}
      </AnimatePresence>
    </div>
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

/** Switcher 是 Spotlight 式的切换器: ⌘K 打开, 列出当前项目的模块与流程以及全部项目, 有待核对内容的文档带橙色提示点. */
function Switcher() {
  const { route, go, docs } = useNav()
  const project = useProject()
  const projects = useProjects().data ?? []
  const status = useStatus()
  const [open, setOpen] = useState(false)
  const current = projects.find((p) => p.id === project)
  const doc = route.view === "doc" ? docs.find((d) => d.id === route.id && kindName(d.kind) === route.kind) : undefined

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
          className="inline-flex h-8 min-w-0 items-center gap-1 rounded-lg px-2 text-[15px] font-semibold transition-colors outline-none hover:bg-fill focus-visible:ring-[3px] focus-visible:ring-ring/40"
        >
          {current ? (
            <>
              <span className={cn("truncate", doc && "max-w-28 shrink-0 font-medium text-muted-foreground")}>{current.name}</span>
              {doc && (
                <>
                  <span className="shrink-0 font-normal text-tertiary">/</span>
                  <span className="truncate">{doc.title || doc.id}</span>
                </>
              )}
            </>
          ) : (
            <span className="truncate">Pairwise</span>
          )}
          <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground" strokeWidth={2.4} />
        </button>
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className={dialogOverlay} />
        <Dialog.Content
          aria-describedby={undefined}
          // 选中后视图已切换, 焦点不回到切换器按钮, 免得留下焦点环.
          onCloseAutoFocus={(e) => e.preventDefault()}
          className={dialogContent}
        >
          <Dialog.Title className="sr-only">切换文档与项目</Dialog.Title>
          <Command loop>
            <div className="flex h-14 items-center gap-3 px-4">
              <SearchIcon className="size-5 shrink-0 text-muted-foreground" />
              <Command.Input
                placeholder={current ? "搜索文档与项目" : "搜索项目"}
                className="h-full min-w-0 flex-1 bg-transparent text-[20px] font-light outline-none placeholder:text-tertiary"
              />
            </div>
            <Command.List className="hairline-t max-h-[min(24rem,56vh)] overflow-y-auto p-1.5">
              <Command.Empty className="py-8 text-center text-[13px] text-muted-foreground">未找到匹配项</Command.Empty>
              {groups.map(([kind, label, Icon]) => {
                const list = docs.filter((d) => d.kind === kind)
                if (list.length === 0) return null
                return (
                  <Command.Group key={kind} heading={label} className={dialogHeading}>
                    {list.map((d) => (
                      <Command.Item
                        key={d.id}
                        value={`${kindName(d.kind)}/${d.id}`}
                        keywords={[d.title, d.id, d.path]}
                        onSelect={() => {
                          setOpen(false)
                          go({ view: "doc", project, kind: kindName(d.kind), id: d.id })
                        }}
                        className={dialogItem}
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
              {projects.length > 0 && (
                <Command.Group heading="项目" className={dialogHeading}>
                  {projects.map((p) => (
                    <Command.Item
                      key={p.id}
                      value={`project/${p.id}`}
                      keywords={[p.name, p.root]}
                      onSelect={() => {
                        setOpen(false)
                        go({ view: "project", project: p.id })
                      }}
                      className={dialogItem}
                    >
                      <FolderIcon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                      <span className="max-w-[50%] shrink-0 truncate">{p.name}</span>
                      <PathText
                        path={p.root}
                        className="min-w-0 flex-1 group-data-[selected=true]/item:text-primary-foreground/70"
                      />
                      {p.id === project && (
                        <CheckIcon className="size-4 shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" strokeWidth={2.4} />
                      )}
                    </Command.Item>
                  ))}
                </Command.Group>
              )}
            </Command.List>
          </Command>
          <div className="hairline-t flex items-center gap-2 px-4 py-2 text-[12px] text-muted-foreground">
            {current && status.data && (
              <>
                <span className="truncate font-medium text-foreground/80">{current.name}</span>
                <span className="h-3 w-px shrink-0 bg-border" />
                <span className="truncate">{status.data.branch}</span>
              </>
            )}
            <span className="ml-auto shrink-0">⌘K</span>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
