import { useEffect, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Command } from "cmdk"
import { Dialog } from "radix-ui"
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronUpIcon,
  CodeIcon,
  CopyIcon,
  FileTextIcon,
  FolderIcon,
  InboxIcon,
  MessageSquareIcon,
  SearchIcon,
  TextSearchIcon,
  WorkflowIcon,
} from "lucide-react"
import { cn } from "cn"

import { PathText } from "@/components/kit"
import { SidebarToggle } from "@/components/sidebar"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DocKind, NoteState } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { usePendingNav } from "@/lib/pending"
import { scopedKey, useLookup, useNotes, usePending, useProject, useProjects, useSearch, useStatus } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { useSidebar } from "@/lib/sidebar"
import { dialogContent, dialogHeading, dialogItem, dialogOverlay, plainTitle, reviewCount } from "@/lib/ui"

const groups = [
  [DocKind.MODULE, "模块", FileTextIcon],
  [DocKind.FLOW, "流程", WorkflowIcon],
] as const

/**
 * AppBar 是半透明材质的顶栏: 左侧侧栏开关与切换器, 右侧意见队列 (有未送出的意见时) 与待办入口.
 * 侧栏常驻时开关与待办入口都在侧栏里, 顶栏不重复.
 */
export function AppBar({ connected }: { connected: boolean }) {
  const { docked } = useSidebar()
  return (
    <header className="material hairline-b relative z-20 shrink-0">
      {/* 开关贴窗口左缘, 与侧栏顶部的开关同一位置, 侧栏显示与隐藏时不跳动. */}
      {!docked && <SidebarToggle className="absolute top-2.5 left-2.5" />}
      {/* 开关不在侧栏里时, 列左缘离窗口太近就让出开关的位置. */}
      <div className="column flex h-[52px] items-center gap-1" style={docked ? undefined : { paddingLeft: "max(var(--gutter), calc(52px - max(0px, (100vw - var(--column)) / 2)))" }}>
        <Switcher />
        <NotesButton />
        <PendingStepper />
        {!docked && <TodoButton />}
      </div>
      <AnimatePresence initial={false}>{!connected && <Disconnected />}</AnimatePresence>
    </header>
  )
}

/** TodoButton 是待办入口, 带全部项目中等待回应的请求数. */
function TodoButton() {
  const { route, go } = useNav()
  const pending = usePending()
  const here = route.view === "home"
  return (
    <button
      type="button"
      aria-pressed={here}
      onClick={() => go({ view: "home" })}
      className={cn(
        "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full pr-3 pl-[10.5px] text-[14px] font-medium transition-colors duration-200 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40",
        pending.length > 0
          ? "bg-primary/12 pr-1.5 text-primary hover:bg-primary/18"
          : cn("bg-fill hover:bg-muted", here ? "text-foreground" : "text-muted-foreground hover:text-foreground"),
      )}
    >
      <InboxIcon className="size-[17px]" />
      待办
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
  )
}

/**
 * PendingStepper 在请求视图中显示当前请求在待回应列表中的位置, 上下箭头切换到前一个与后一个;
 * ⌥⌘↑ 与 ⌥⌘↓ 在任一视图都可用, 不在请求视图时 ⌥⌘↓ 打开第一个待回应请求.
 */
function PendingStepper() {
  const { route } = useNav()
  const { index, total, prev, next } = usePendingNav()

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || !e.metaKey || e.ctrlKey || e.shiftKey) return
      const step = e.key === "ArrowUp" ? prev : e.key === "ArrowDown" ? next : undefined
      if (!step) return
      e.preventDefault()
      step()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [prev, next])

  if (route.view !== "request" || (total === 0 && !prev)) return null
  return (
    <div className="mr-1.5 flex shrink-0 items-center gap-0.5">
      <span className="mr-1 text-[13px] whitespace-nowrap text-muted-foreground tabular-nums max-sm:hidden">{index >= 0 ? `${index + 1} / ${total}` : `待回应 ${total}`}</span>
      <StepButton label="上一个待回应" keys="⌥⌘↑" icon={ChevronUpIcon} onClick={prev} />
      <StepButton label="下一个待回应" keys="⌥⌘↓" icon={ChevronDownIcon} onClick={next} />
    </div>
  )
}

function StepButton({ label, keys, icon: Icon, onClick }: { label: string; keys: string; icon: typeof ChevronUpIcon; onClick?: () => void }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={label}
          aria-disabled={!onClick}
          onClick={onClick}
          className="inline-flex size-8 items-center justify-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-fill hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40 aria-disabled:pointer-events-none aria-disabled:opacity-35"
        >
          <Icon className="size-[18px]" />
        </button>
      </TooltipTrigger>
      <TooltipContent>
        {label}
        <span className="ml-2 text-muted-foreground">{keys}</span>
      </TooltipContent>
    </Tooltip>
  )
}

/** NotesButton 在文档与请求视图中、当前项目有未送出的意见时出现, 打开意见队列; 项目的各分页自己带有意见数. */
function NotesButton() {
  const { route, go } = useNav()
  const project = useProject()
  const queued = useNotes().data?.notes.filter((n) => n.state === NoteState.QUEUED).length ?? 0
  return (
    <div className="ml-auto flex items-center">
      <AnimatePresence initial={false}>
        {(route.view === "doc" || route.view === "request") && queued > 0 && (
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
      <div className="column flex items-center gap-2 pb-2.5">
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

/**
 * Switcher 是 Spotlight 式的切换器: ⌘K 打开, 列出等待回应的请求、当前项目的模块与流程以及全部项目, 有待核对内容的文档带橙色提示点.
 * 输入文字时另列出正文中的匹配, 选中后定位到区块.
 * 输入形如源码路径 (含 / 或 .) 时, 另列出 scope 覆盖该路径的模块, 与 pair lookup 相同.
 */
function Switcher() {
  const { route, go, docs } = useNav()
  const project = useProject()
  const projects = useProjects().data ?? []
  const status = useStatus()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const close = () => {
    setOpen(false)
    setSearch("")
  }
  const path = sourcePath(search, !!project)
  const lookup = useLookup(open ? path : "")
  const owners = (path && lookup.data?.path === path ? lookup.data.docs : undefined) ?? []
  const hits = useSearch(open ? search.trim() : "")
  const pending = usePending()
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
    <Dialog.Root
      open={open}
      onOpenChange={(o) => (o ? setOpen(true) : close())}
    >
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
                value={search}
                onValueChange={setSearch}
                placeholder="搜索"
                className="h-full min-w-0 flex-1 bg-transparent text-[20px] font-light outline-none placeholder:text-tertiary"
              />
            </div>
            <Command.List className="hairline-t max-h-[min(24rem,56vh)] overflow-y-auto p-1.5">
              <Command.Empty className="py-8 text-center text-[13px] text-muted-foreground">未找到匹配项</Command.Empty>
              {owners.length > 0 && (
                <Command.Group heading="覆盖该路径的模块" className={dialogHeading}>
                  {owners.map((d) => (
                    <Command.Item
                      key={d.id}
                      value={`lookup/${d.id}`}
                      keywords={[search]}
                      onSelect={() => {
                        close()
                        go({ view: "doc", project, kind: kindName(d.kind), id: d.id })
                      }}
                      className={dialogItem}
                    >
                      <CodeIcon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                      <span className="min-w-0 truncate">{d.title || d.id}</span>
                      <span className="min-w-0 flex-1 truncate text-[13px] text-muted-foreground group-data-[selected=true]/item:text-primary-foreground/70">
                        {d.id}
                      </span>
                    </Command.Item>
                  ))}
                </Command.Group>
              )}
              {pending.length > 0 && (
                <Command.Group heading="等待回应" className={dialogHeading}>
                  {pending.map((s) => (
                    <Command.Item
                      key={scopedKey(s)}
                      value={`request/${scopedKey(s)}`}
                      keywords={[s.request.title, s.project.name]}
                      onSelect={() => {
                        close()
                        go({ view: "request", project: s.project.id, id: s.request.id })
                      }}
                      className={dialogItem}
                    >
                      <InboxIcon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                      <span className="min-w-0 truncate">{plainTitle(s.request.title)}</span>
                      <span className="min-w-0 flex-1 truncate text-[13px] text-muted-foreground group-data-[selected=true]/item:text-primary-foreground/70">
                        {s.project.name}
                      </span>
                    </Command.Item>
                  ))}
                </Command.Group>
              )}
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
                          close()
                          go({ view: "doc", project, kind: kindName(d.kind), id: d.id })
                        }}
                        className={dialogItem}
                      >
                        <Icon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                        <span className="min-w-0 truncate">{d.title || d.id}</span>
                        <span className="min-w-0 flex-1 truncate text-[13px] text-muted-foreground group-data-[selected=true]/item:text-primary-foreground/70">
                          {d.id}
                        </span>
                        {reviewCount(d) > 0 && (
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
                        close()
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
              {hits.length > 0 && (
                <Command.Group heading="正文" className={dialogHeading}>
                  {hits.map(({ project: p, hit: h }) => (
                    <Command.Item
                      key={`${p.id}/${h.docId}/${h.sectionId}`}
                      value={`search/${p.id}/${h.docId}/${h.sectionId}`}
                      // 结果由常驻进程筛选, 以输入本身为关键词, 不再被 cmdk 过滤.
                      keywords={[search]}
                      onSelect={() => {
                        close()
                        go({ view: "doc", project: p.id, kind: kindName(h.kind), id: h.docId, sec: h.sectionId || undefined })
                      }}
                      className={cn(dialogItem, h.text && "h-auto py-1.5")}
                    >
                      <TextSearchIcon className="size-[17px] shrink-0 text-primary group-data-[selected=true]/item:text-primary-foreground" />
                      <span className="flex min-w-0 flex-1 flex-col">
                        <span className="truncate">
                          {[current ? "" : p.name, h.docTitle || h.docId, plainTitle(h.sectionTitle)].filter(Boolean).join(" › ")}
                        </span>
                        {h.text && (
                          <span className="truncate text-[13px] text-muted-foreground group-data-[selected=true]/item:text-primary-foreground/70">{h.text}</span>
                        )}
                      </span>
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

/** sourcePath 在输入形如源码路径时返回它, 去掉开头的 ./; 不在项目中或不像路径时返回空串. */
function sourcePath(search: string, inProject: boolean): string {
  const s = search.trim().replace(/^\.\//, "")
  return inProject && /[/.]/.test(s) && !/\s/.test(s) ? s : ""
}
