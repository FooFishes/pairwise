import { useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Dialog } from "radix-ui"
import {
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  HistoryIcon,
  InboxIcon,
  LayoutGridIcon,
  MessageSquareIcon,
  PanelLeftIcon,
  PlusIcon,
  WorkflowIcon,
  type LucideIcon,
} from "lucide-react"
import { cn } from "cn"

import { AddProject } from "@/components/add-project"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DocKind, NoteState, type DocSummary, type Project, type StatusResponse } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { ProjectContext, useNotes, usePending, useProjects, useStatuses } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { useSidebar } from "@/lib/sidebar"
import { dialogOverlay } from "@/lib/ui"

const width = 260
const ease = [0.25, 0.1, 0.25, 1] as const

/** SidebarToggle 显示或隐藏侧栏. */
export function SidebarToggle({ className }: { className?: string }) {
  const s = useSidebar()
  const shown = s.docked || s.drawer
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={shown ? "隐藏侧栏" : "显示侧栏"}
          aria-expanded={shown}
          onClick={s.toggle}
          className={cn(
            "inline-flex size-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-fill hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40",
            className,
          )}
        >
          <PanelLeftIcon className="size-[17px]" />
        </button>
      </TooltipTrigger>
      <TooltipContent>
        {shown ? "隐藏侧栏" : "显示侧栏"}
        <span className="ml-2 text-muted-foreground">⌃⌘S</span>
      </TooltipContent>
    </Tooltip>
  )
}

/** Sidebar 是全部项目的导航: 宽窗口下常驻内容左侧, 窄窗口下作为抽屉滑出, 进入任一视图后收起. */
export function Sidebar() {
  const s = useSidebar()

  if (s.wide) {
    return (
      <AnimatePresence initial={false}>
        {s.docked && (
          <motion.aside
            key="sidebar"
            initial={{ width: 0 }}
            animate={{ width }}
            exit={{ width: 0 }}
            transition={{ duration: 0.25, ease }}
            className="hairline-r shrink-0 overflow-hidden bg-background"
          >
            <div style={{ width }} className="h-full bg-fill">
              <SidebarBody />
            </div>
          </motion.aside>
        )}
      </AnimatePresence>
    )
  }
  return (
    <Dialog.Root open={s.drawer} onOpenChange={s.setDrawer}>
      <Dialog.Portal>
        <Dialog.Overlay className={dialogOverlay} />
        <Dialog.Content
          aria-describedby={undefined}
          // 焦点落在抽屉本身而不是首个按钮上, 免得滑出时弹出开关的提示.
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            ;(e.currentTarget as HTMLElement).focus()
          }}
          onCloseAutoFocus={(e) => e.preventDefault()}
          className="fixed inset-y-0 left-0 z-50 w-[min(18rem,85vw)] bg-background shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_24px_60px_rgb(0_0_0/0.22)] outline-none duration-250 ease-[cubic-bezier(0.25,0.1,0.25,1)] data-[state=closed]:animate-out data-[state=closed]:slide-out-to-left data-[state=open]:animate-in data-[state=open]:slide-in-from-left dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_24px_60px_rgb(0_0_0/0.6)]"
        >
          <Dialog.Title className="sr-only">侧栏</Dialog.Title>
          <div className="h-full bg-fill">
            <SidebarBody />
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** SidebarBody 列出待回应、全部项目与每个项目; 当前项目默认展开, 其下是改动、意见与按流程和模块分组的文档. */
function SidebarBody() {
  const { route, go } = useNav()
  const projects = useProjects().data ?? []
  const statuses = useStatuses(projects)
  const pending = usePending()
  const [adding, setAdding] = useState(false)
  // 用户未操作过的项目只在是当前项目时展开.
  const { expanded, setExpanded } = useSidebar()
  const current = "project" in route ? route.project : ""

  return (
    <nav aria-label="侧栏" className="flex h-full flex-col">
      <div className="flex h-[52px] shrink-0 items-center px-2.5">
        <SidebarToggle />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto overscroll-contain px-2.5 pb-4">
        <Item
          icon={InboxIcon}
          label="待回应"
          active={route.view === "waiting"}
          onClick={() => go({ view: "waiting" })}
          trailing={<Badge count={pending.length} />}
        />
        <Item icon={LayoutGridIcon} label="全部项目" active={route.view === "home"} onClick={() => go({ view: "home" })} />
        <div className="px-2 pt-4 pb-1 text-[12px] font-semibold text-muted-foreground">项目</div>
        {projects.map((p, i) => (
          <ProjectNode
            key={p.id}
            project={p}
            status={statuses[i]?.data}
            waiting={pending.filter((s) => s.project.id === p.id).length}
            open={!p.error && (expanded[p.id] ?? p.id === current)}
            onToggle={(open) => setExpanded(p.id, open)}
          />
        ))}
        <Item icon={PlusIcon} label="添加项目…" tone="primary" onClick={() => setAdding(true)} />
      </div>
      <AddProject open={adding} onOpenChange={setAdding} />
    </nav>
  )
}

function ProjectNode({
  project: p,
  status,
  waiting,
  open,
  onToggle,
}: {
  project: Project
  status?: StatusResponse
  waiting: number
  open: boolean
  onToggle: (open: boolean) => void
}) {
  const { route, go } = useNav()
  return (
    <div className="flex flex-col gap-px">
      <Item
        icon={FolderIcon}
        tone={p.error ? "destructive" : undefined}
        label={p.name}
        title={p.error ? p.error.split("\n")[0] : p.root}
        active={route.view === "project" && route.project === p.id}
        onClick={() => go({ view: "project", project: p.id })}
        leading={
          <button
            type="button"
            aria-label={open ? "收起" : "展开"}
            aria-expanded={open}
            disabled={!!p.error}
            onClick={(e) => {
              e.stopPropagation()
              onToggle(!open)
            }}
            className="-ml-1 inline-flex size-4 shrink-0 items-center justify-center rounded text-tertiary outline-none hover:text-foreground disabled:invisible"
          >
            <ChevronRightIcon
              className={cn("size-3.5 transition-transform duration-200", open && "rotate-90")}
              strokeWidth={2.6}
            />
          </button>
        }
        trailing={<Badge count={waiting} />}
      />
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.22, ease }}
            className="overflow-hidden"
          >
            <ProjectContext value={p.id}>
              <ProjectChildren project={p.id} docs={status?.docs ?? []} />
            </ProjectContext>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

const groups = [
  [DocKind.FLOW, "流程", WorkflowIcon],
  [DocKind.MODULE, "模块", FileTextIcon],
] as const

const needsReview = (d: DocSummary) => d.pendingCount + d.pointCount > 0

/** ProjectChildren 是展开的项目: 改动、意见与文档. 文档取自状态概况, 不为每个项目另取文档列表. */
function ProjectChildren({ project, docs }: { project: string; docs: DocSummary[] }) {
  const { route, go } = useNav()
  const queued = useNotes().data?.notes.filter((n) => n.state === NoteState.QUEUED).length ?? 0
  const here = "project" in route && route.project === project
  return (
    <div className="flex flex-col gap-px pb-1 pl-5">
      <Item
        icon={HistoryIcon}
        label="改动"
        size="sm"
        active={here && route.view === "changes"}
        onClick={() => go({ view: "changes", project })}
      />
      <Item
        icon={MessageSquareIcon}
        label="意见"
        size="sm"
        active={here && route.view === "notes"}
        onClick={() => go({ view: "notes", project })}
        trailing={queued > 0 && <span className="text-[12px] text-muted-foreground tabular-nums">{queued}</span>}
      />
      {groups.map(([kind, label, Icon]) => {
        const list = docs.filter((d) => d.kind === kind)
        if (list.length === 0) return null
        return (
          <div key={kind} className="flex flex-col gap-px">
            <div className="px-2 pt-2.5 pb-0.5 text-[11px] font-semibold text-muted-foreground">{label}</div>
            {list.map((d) => (
              <Item
                key={d.id}
                icon={Icon}
                label={d.title || d.id}
                title={d.id}
                size="sm"
                active={here && route.view === "doc" && route.id === d.id && route.kind === kindName(d.kind)}
                onClick={() => go({ view: "doc", project, kind: kindName(d.kind), id: d.id })}
                trailing={needsReview(d) && <span aria-label="包含待核对内容" className="size-1.5 shrink-0 rounded-full bg-pending" />}
              />
            ))}
          </div>
        )
      })}
    </div>
  )
}

/** Item 是侧栏的一行: macOS 源列表式的行高与选中态. */
function Item({
  icon: Icon,
  label,
  title,
  active,
  onClick,
  leading,
  trailing,
  tone,
  size = "md",
}: {
  icon: LucideIcon
  label: string
  title?: string
  active?: boolean
  onClick: () => void
  leading?: ReactNode
  trailing?: ReactNode
  tone?: "primary" | "destructive"
  size?: "md" | "sm"
}) {
  return (
    <div
      role="link"
      tabIndex={0}
      title={title}
      aria-current={active ? "page" : undefined}
      onClick={onClick}
      onKeyDown={(e) => {
        // 行内按钮上的回车只触发按钮自身.
        if (e.key === "Enter" && e.target === e.currentTarget) onClick()
      }}
      className={cn(
        "flex shrink-0 cursor-default items-center gap-2 rounded-md px-2 outline-none transition-colors duration-150 focus-visible:ring-[3px] focus-visible:ring-ring/40",
        size === "md" ? "h-8 text-[14px]" : "h-7 text-[13px]",
        active ? "bg-muted font-medium text-foreground" : "hover:bg-fill",
        tone === "primary" && "text-primary",
      )}
    >
      {leading}
      <Icon
        className={cn(
          "shrink-0",
          size === "md" ? "size-[17px]" : "size-[15px]",
          tone === "destructive" ? "text-destructive" : "text-primary",
        )}
      />
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {trailing}
    </div>
  )
}

/** Badge 是等待回应的请求数, 为零时不显示. */
function Badge({ count }: { count: number }) {
  return (
    <AnimatePresence initial={false} mode="popLayout">
      {count > 0 && (
        <motion.span
          key={count}
          initial={{ scale: 0.5, opacity: 0 }}
          animate={{ scale: 1, opacity: 1 }}
          exit={{ scale: 0.5, opacity: 0 }}
          transition={{ type: "spring", bounce: 0.4, duration: 0.4 }}
          aria-label={`${count} 条请求等待回应`}
          className="min-w-[18px] shrink-0 rounded-full bg-primary px-1.5 text-center text-[11px] leading-[18px] font-semibold text-primary-foreground tabular-nums"
        >
          {count}
        </motion.span>
      )}
    </AnimatePresence>
  )
}
