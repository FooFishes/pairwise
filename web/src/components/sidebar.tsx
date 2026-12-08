import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react"
import { AnimatePresence, motion } from "motion/react"
import { Dialog } from "radix-ui"
import {
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  InboxIcon,
  LayoutGridIcon,
  PanelLeftIcon,
  PlusIcon,
  WorkflowIcon,
  type LucideIcon,
} from "lucide-react"
import { cn } from "cn"

import { AddProject } from "@/components/add-project"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DocKind, type DocSummary, type Project, type StatusResponse } from "@/gen/pair/v1/pair_pb"
import { routeHash, useNav, type Route } from "@/lib/nav"
import { usePending, useProjects, useStatuses } from "@/lib/queries"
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
          className="fixed inset-y-0 left-0 z-50 w-[min(260px,85vw)] bg-background shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_24px_60px_rgb(0_0_0/0.22)] outline-none duration-250 ease-[cubic-bezier(0.25,0.1,0.25,1)] data-[state=closed]:animate-out data-[state=closed]:slide-out-to-left data-[state=open]:animate-in data-[state=open]:slide-in-from-left dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_24px_60px_rgb(0_0_0/0.6)]"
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

/**
 * SidebarBody 列出待回应、全部项目与每个项目; 展开的项目其下是按流程和模块分组的文档.
 * 项目内的总览、改动与意见由内容区的分段控件切换, 侧栏不重复.
 */
function SidebarBody() {
  const { route } = useNav()
  const projects = useProjects().data ?? []
  const statuses = useStatuses(projects)
  const pending = usePending()
  const [adding, setAdding] = useState(false)
  const { expanded, setExpanded } = useSidebar()
  // 同名项目带上所在目录, 否则无法区分.
  const names = new Map<string, number>()
  for (const p of projects) names.set(p.name, (names.get(p.name) ?? 0) + 1)

  return (
    <nav aria-label="侧栏" className="flex h-full flex-col" onKeyDown={moveFocus}>
      <div className="flex h-[52px] shrink-0 items-center px-2.5">
        <SidebarToggle />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto overscroll-contain px-2.5 pb-4">
        <Item
          icon={InboxIcon}
          label="待回应"
          to={{ view: "waiting" }}
          active={route.view === "waiting"}
          trailing={<Badge count={pending.length} />}
        />
        <Item icon={LayoutGridIcon} label="全部项目" to={{ view: "home" }} active={route.view === "home"} />
        {projects.length > 0 && <div className="px-2 pt-4 pb-1 text-[12px] font-semibold text-muted-foreground">项目</div>}
        {projects.map((p, i) => (
          <ProjectNode
            key={p.id}
            project={p}
            detail={names.get(p.name)! > 1 ? parentName(p.root) : undefined}
            status={statuses[i]?.data}
            waiting={pending.filter((s) => s.project.id === p.id).length}
            open={!p.error && !!expanded[p.id]}
            onToggle={(open) => setExpanded(p.id, open)}
          />
        ))}
        <Item icon={PlusIcon} label="添加项目…" tone="primary" onClick={() => setAdding(true)} />
      </div>
      <AddProject open={adding} onOpenChange={setAdding} />
    </nav>
  )
}

const parentName = (root: string) => root.split(/[\\/]/).filter(Boolean).at(-2)

/** moveFocus 让上下方向键在侧栏的行之间移动焦点, 与 macOS 源列表一致. */
function moveFocus(e: KeyboardEvent<HTMLElement>) {
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return
  const items = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-sidebar-item]")]
  const i = items.indexOf(document.activeElement as HTMLElement)
  if (i < 0) return
  e.preventDefault()
  items[Math.min(items.length - 1, Math.max(0, i + (e.key === "ArrowDown" ? 1 : -1)))].focus()
}

function ProjectNode({
  project: p,
  detail,
  status,
  waiting,
  open,
  onToggle,
}: {
  project: Project
  detail?: string
  status?: StatusResponse
  waiting: number
  open: boolean
  onToggle: (open: boolean) => void
}) {
  const { route } = useNav()
  const here = "project" in route && route.project === p.id
  const docs = status?.docs ?? []
  const expandable = !p.error && docs.length > 0
  return (
    <div className="flex flex-col gap-px">
      <div className="group/project relative">
        <Item
          icon={FolderIcon}
          tone={p.error ? "destructive" : undefined}
          label={p.name}
          detail={detail}
          title={p.error ? p.error.split("\n")[0] : p.root}
          to={{ view: "project", project: p.id }}
          // 文档行可见时由文档行标出所在位置, 否则由项目行标出.
          active={here && (route.view !== "doc" || !open)}
          onKeyDown={(e) => {
            if (!expandable) return
            if (e.key === "ArrowRight" && !open) onToggle(true)
            else if (e.key === "ArrowLeft" && open) onToggle(false)
          }}
          trailing={
            <>
              {/* 收起时项目行代为提示其中有待核对的文档. */}
              {!open && docs.some(needsReview) && <Dot />}
              <Badge count={waiting} />
              <span className="w-4 shrink-0" />
            </>
          }
        />
        {expandable && (
          <button
            type="button"
            tabIndex={-1}
            aria-label={open ? "收起" : "展开"}
            aria-expanded={open}
            onClick={() => onToggle(!open)}
            className="absolute top-1/2 right-1 inline-flex size-6 -translate-y-1/2 items-center justify-center rounded-md text-tertiary outline-none hover:text-foreground"
          >
            <ChevronRightIcon className={cn("size-3.5 transition-transform duration-200", open && "rotate-90")} strokeWidth={2.6} />
          </button>
        )}
      </div>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.22, ease }}
            className="overflow-hidden"
          >
            <Docs project={p.id} docs={docs} />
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

/** Docs 是展开的项目下按流程与模块分组的文档, 取自状态概况, 不为每个项目另取文档列表; 文档图标与项目名称对齐. */
function Docs({ project, docs }: { project: string; docs: DocSummary[] }) {
  const { route } = useNav()
  const here = "project" in route && route.project === project
  return (
    <div className="flex flex-col gap-px pb-1.5 pl-[25px]">
      {groups.map(([kind, label, Icon]) => {
        const list = docs.filter((d) => d.kind === kind)
        if (list.length === 0) return null
        return (
          <div key={kind} className="flex flex-col gap-px">
            <div className="px-2 pt-2 pb-0.5 text-[12px] font-semibold text-muted-foreground">{label}</div>
            {list.map((d) => (
              <Item
                key={d.id}
                icon={Icon}
                label={d.title || d.id}
                title={d.id}
                size="sm"
                to={{ view: "doc", project, kind: kindName(d.kind), id: d.id }}
                active={here && route.view === "doc" && route.id === d.id && route.kind === kindName(d.kind)}
                trailing={needsReview(d) && <Dot />}
              />
            ))}
          </div>
        )
      })}
    </div>
  )
}

/**
 * Item 是侧栏的一行: macOS 源列表式的行高与选中态. 带 to 的行是真正的链接, 可 ⌘ 点击在新标签页打开;
 * 选中态只换底色与图标颜色, 不改字重, 文字宽度不变.
 */
function Item({
  icon: Icon,
  label,
  detail,
  title,
  to,
  active,
  onClick,
  onKeyDown,
  trailing,
  tone,
  size = "md",
}: {
  icon: LucideIcon
  label: string
  detail?: string
  title?: string
  to?: Route
  active?: boolean
  onClick?: () => void
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void
  trailing?: ReactNode
  tone?: "primary" | "destructive"
  size?: "md" | "sm"
}) {
  const { go } = useNav()
  const ref = useRef<HTMLElement>(null)
  // 选中的行滚入可见范围, 例如从等待列表进入的文档位于侧栏下方时.
  useEffect(() => {
    if (active) ref.current?.scrollIntoView({ block: "nearest" })
  }, [active])

  const className = cn(
    "flex w-full shrink-0 cursor-default items-center gap-2 rounded-md px-2 text-left outline-none transition-colors duration-150 focus-visible:ring-[3px] focus-visible:ring-ring/40",
    size === "md" ? "h-8 text-[14px]" : "h-7 text-[13px]",
    active ? "bg-primary/12 dark:bg-primary/20" : "hover:bg-fill group-hover/project:bg-fill",
    tone === "primary" && "text-primary",
  )
  const body = (
    <>
      <Icon
        className={cn(
          "shrink-0",
          size === "md" ? "size-[17px]" : "size-[15px]",
          tone === "destructive" ? "text-destructive" : active || tone === "primary" ? "text-primary" : "text-muted-foreground",
        )}
      />
      <span className="min-w-0 truncate">{label}</span>
      {detail && <span className="min-w-0 shrink-[2] truncate text-[12px] text-muted-foreground">{detail}</span>}
      <span className="flex-1" />
      {trailing}
    </>
  )
  if (!to) {
    return (
      <button ref={ref as RefObject<HTMLButtonElement>} type="button" data-sidebar-item onClick={onClick} className={className}>
        {body}
      </button>
    )
  }
  return (
    <a
      ref={ref as RefObject<HTMLAnchorElement>}
      href={routeHash(to)}
      title={title}
      data-sidebar-item
      aria-current={active ? "page" : undefined}
      onKeyDown={onKeyDown}
      onClick={(e) => {
        // 带修饰键或非主键的点击交给浏览器, 在新标签页或新窗口打开.
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return
        e.preventDefault()
        go(to)
      }}
      className={className}
    >
      {body}
    </a>
  )
}

/** Dot 提示其中有待核对内容. */
function Dot() {
  return <span aria-label="包含待核对内容" className="size-1.5 shrink-0 rounded-full bg-pending" />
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
