import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode, type RefObject } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ContextMenu, Dialog, DropdownMenu } from "radix-ui"
import {
  ChevronRightIcon,
  EllipsisIcon,
  EyeIcon,
  FileTextIcon,
  FolderIcon,
  InboxIcon,
  LayoutGridIcon,
  PanelLeftIcon,
  PlusIcon,
  SignpostIcon,
  WorkflowIcon,
  type LucideIcon,
} from "lucide-react"
import { toast } from "sonner"
import { cn } from "cn"

import { AddProject } from "@/components/add-project"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DocKind, InteractionKind, type DocSummary, type Project, type StatusResponse } from "@/gen/pair/v1/pair_pb"
import { routeHash, useNav, type Route } from "@/lib/nav"
import { usePending, useProjects, useRemoveProject, useStatuses, type Scoped } from "@/lib/queries"
import { kindLabels, kindName } from "@/lib/rpc"
import { isOpen, useSidebar, widths } from "@/lib/sidebar"
import { dialogOverlay } from "@/lib/ui"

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

/** Sidebar 是全部项目的导航: 宽窗口下常驻内容左侧, 可拖拽右缘调整宽度; 窄窗口下作为抽屉滑出, 进入任一视图后收起. */
export function Sidebar() {
  const s = useSidebar()
  const [dragging, setDragging] = useState(false)

  if (s.wide) {
    return (
      <AnimatePresence initial={false}>
        {s.docked && (
          <motion.aside
            key="sidebar"
            initial={{ width: 0 }}
            animate={{ width: s.width }}
            exit={{ width: 0 }}
            // 拖拽时宽度直接跟随指针, 不做过渡.
            transition={dragging ? { duration: 0 } : { duration: 0.25, ease }}
            className="hairline-r relative shrink-0 overflow-hidden bg-background"
          >
            <div style={{ width: s.width }} className="h-full bg-fill">
              <SidebarBody />
            </div>
            <Resizer onDragging={setDragging} />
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
 * Resizer 是侧栏右缘的分隔条: 拖拽调整宽度, 拖过最小宽度再往左即收起侧栏, 双击恢复默认宽度;
 * 获得焦点后左右方向键也能调整. 宽度上限还要给内容区留出空间.
 */
function Resizer({ onDragging }: { onDragging: (dragging: boolean) => void }) {
  const s = useSidebar()
  const max = () => Math.max(widths.min, Math.min(widths.max, innerWidth - 560))
  const clamp = (w: number) => Math.round(Math.min(max(), Math.max(widths.min, w)))
  // 拖拽期间监听整个窗口: 拖到收起后分隔条随侧栏卸载, 拖拽仍要继续, 拖回右侧时侧栏重新显示.
  const drag = (e: PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return
    e.preventDefault()
    // 拖到收起时恢复拖拽开始时的宽度, 再次显示仍是原来的宽度.
    const start = s.width
    const move = (ev: globalThis.PointerEvent) => {
      const collapsed = ev.clientX < widths.collapse
      s.setDocked(!collapsed)
      s.setWidth(collapsed ? start : clamp(ev.clientX))
    }
    const up = () => {
      removeEventListener("pointermove", move)
      removeEventListener("pointerup", up)
      removeEventListener("pointercancel", up)
      document.documentElement.classList.remove("resizing")
      onDragging(false)
    }
    addEventListener("pointermove", move)
    addEventListener("pointerup", up)
    addEventListener("pointercancel", up)
    document.documentElement.classList.add("resizing")
    onDragging(true)
  }
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="调整侧栏宽度"
      aria-valuemin={widths.min}
      aria-valuemax={widths.max}
      aria-valuenow={s.width}
      tabIndex={0}
      onPointerDown={drag}
      onDoubleClick={() => s.setWidth(widths.initial)}
      onKeyDown={(e) => {
        const step = e.key === "ArrowLeft" ? -16 : e.key === "ArrowRight" ? 16 : 0
        if (!step) return
        e.preventDefault()
        s.setWidth(clamp(s.width + step))
      }}
      className="absolute inset-y-0 right-0 z-10 w-1.5 cursor-col-resize outline-none after:absolute after:inset-y-0 after:right-0 after:w-px after:transition-colors after:duration-150 hover:after:bg-primary/40 focus-visible:after:w-[3px] focus-visible:after:bg-ring/60 [.resizing_&]:after:bg-primary/60"
    />
  )
}

/**
 * SidebarBody 是侧栏的内容: 全部项目, 待回应及其中的每条请求, 每个项目及其下按流程与模块分组的文档.
 * 项目内的总览、改动与意见由内容区的分段控件切换, 侧栏不重复.
 * 整个列表只占一个 Tab 停靠点, 落在当前选中的行上, 行之间用方向键移动, 与 macOS 源列表一致.
 */
function SidebarBody() {
  const { route } = useNav()
  const q = useProjects()
  const projects = q.data ?? []
  const statuses = useStatuses(projects)
  const pending = usePending()
  const [adding, setAdding] = useState(false)
  const { open, setOpen } = useSidebar()
  const nav = useRef<HTMLElement>(null)
  // 同名项目带上所在目录, 否则无法区分.
  const names = new Map<string, number>()
  for (const p of projects) names.set(p.name, (names.get(p.name) ?? 0) + 1)
  const detail = (p: Project) => (names.get(p.name)! > 1 ? parentName(p.root) : undefined)
  const waitingOpen = pending.length > 0 && isOpen(open, ":waiting")
  // 当前请求列在待回应之下时, 由请求行标出所在位置.
  const requestListed =
    route.view === "request" && waitingOpen && pending.some((s) => s.project.id === route.project && s.request.id === route.id)

  // 每次渲染后把 Tab 停靠点放在获得焦点的行上, 焦点在侧栏之外时放在选中的行上.
  useLayoutEffect(() => {
    const items = [...(nav.current?.querySelectorAll<HTMLElement>("[data-sidebar-item]") ?? [])]
    const focused = items.find((el) => el === document.activeElement)
    const target = focused ?? items.find((el) => el.getAttribute("aria-current")) ?? items[0]
    for (const el of items) el.tabIndex = el === target ? 0 : -1
  })

  return (
    <nav ref={nav} aria-label="侧栏" className="flex h-full flex-col" onKeyDown={moveFocus}>
      <div className="flex h-[52px] shrink-0 items-center px-2.5">
        <SidebarToggle />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto overscroll-contain px-2.5 pb-4">
        <Item icon={LayoutGridIcon} label="全部项目" to={{ view: "home" }} active={route.view === "home"} />
        <Node
          head={
            <Item
              icon={InboxIcon}
              label="待回应"
              to={{ view: "waiting" }}
              active={route.view === "waiting"}
              expanded={pending.length > 0 ? waitingOpen : undefined}
              trailing={
                <>
                  <Badge count={pending.length} />
                  {pending.length > 0 && <span className="w-4 shrink-0" />}
                </>
              }
            />
          }
          open={waitingOpen}
          expandable={pending.length > 0}
          onToggle={(o) => setOpen(":waiting", o)}
        >
          <div className="flex flex-col gap-px pb-1.5 pl-[25px]">
            {pending.map((s) => (
              <RequestItem key={`${s.project.id}/${s.request.id}`} item={s} showProject={projects.length > 1} />
            ))}
          </div>
        </Node>
        <Section
          label="项目"
          open={isOpen(open, ":projects")}
          onToggle={(o) => setOpen(":projects", o)}
          action={
            <Tooltip>
              <TooltipTrigger asChild>
                {/* 与箭头和更多按钮一样只供指针使用, 列表只占一个 Tab 停靠点; 键盘可从全部项目添加. */}
                <button
                  type="button"
                  tabIndex={-1}
                  aria-label="添加项目…"
                  onClick={() => setAdding(true)}
                  className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-fill hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40"
                >
                  <PlusIcon className="size-4" />
                </button>
              </TooltipTrigger>
              <TooltipContent>添加项目…</TooltipContent>
            </Tooltip>
          }
        >
          {q.isPending ? (
            <div className="flex flex-col gap-2 px-2 py-1.5">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} className="h-5 rounded-md" style={{ width: `${70 - i * 15}%` }} />
              ))}
            </div>
          ) : projects.length === 0 ? (
            <Item icon={PlusIcon} label="添加项目…" tone="primary" onClick={() => setAdding(true)} />
          ) : (
            projects.map((p, i) => (
              <ProjectNode
                key={p.id}
                project={p}
                detail={detail(p)}
                status={statuses[i]?.data}
                waiting={pending.filter((s) => s.project.id === p.id).length}
                open={!p.error && isOpen(open, p.id)}
                onToggle={(o) => setOpen(p.id, o)}
                requestListed={requestListed}
              />
            ))
          )}
        </Section>
      </div>
      <AddProject open={adding} onOpenChange={setAdding} />
    </nav>
  )
}

const parentName = (root: string) => root.split(/[\\/]/).filter(Boolean).at(-2)

/**
 * moveFocus 是侧栏的键盘导航: 上下方向键与 Home、End 在行之间移动; 展开的行按右方向键进入第一个子行,
 * 子行按左方向键回到所属的行; Shift+F10 打开行的右键菜单. 展开与收起由行自己处理, 处理过的按键不再移动焦点.
 */
function moveFocus(e: KeyboardEvent<HTMLElement>) {
  if (e.defaultPrevented) return
  const items = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-sidebar-item]")]
  const el = document.activeElement as HTMLElement
  const i = items.indexOf(el)
  if (i < 0) return
  // macOS 的浏览器没有打开右键菜单的按键, Shift+F10 在行下方打开.
  if (e.key === "F10" && e.shiftKey) {
    e.preventDefault()
    const r = el.getBoundingClientRect()
    el.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: r.left + 24, clientY: r.bottom }))
    return
  }
  let next: HTMLElement | null | undefined
  if (e.key === "ArrowDown") next = items[i + 1]
  else if (e.key === "ArrowUp") next = items[i - 1]
  else if (e.key === "Home") next = items[0]
  else if (e.key === "End") next = items.at(-1)
  else if (e.key === "ArrowRight" && el.dataset.expanded === "true") next = items[i + 1]
  else if (e.key === "ArrowLeft") next = el.closest("[data-sidebar-children]")?.parentElement?.querySelector("[data-sidebar-item]")
  if (!next) return
  e.preventDefault()
  next.focus()
}

/**
 * Node 是可展开的一行: 行本身是链接, 右侧的箭头与左右方向键展开或收起其下的子行.
 * 子行容器带 data-sidebar-children, 键盘导航据此找回所属的行.
 */
function Node({
  head,
  open,
  expandable,
  onToggle,
  menu,
  children,
}: {
  head: ReactNode
  open: boolean
  expandable: boolean
  onToggle: (open: boolean) => void
  menu?: Action[]
  children: ReactNode
}) {
  const row = (
    <div
      className="group/node relative"
      onKeyDown={(e) => {
        if (!expandable || !(e.target as HTMLElement).hasAttribute("data-sidebar-item")) return
        if (e.key === "ArrowRight" && !open) onToggle(true)
        else if (e.key === "ArrowLeft" && open) onToggle(false)
        else return
        e.preventDefault()
      }}
    >
      {head}
      <div className="absolute inset-y-0 right-1 flex items-center">
        {menu && <MoreButton actions={menu} />}
        {expandable && (
          <button
            type="button"
            tabIndex={-1}
            aria-label={open ? "收起" : "展开"}
            aria-expanded={open}
            onClick={() => onToggle(!open)}
            className="inline-flex size-6 items-center justify-center rounded-md text-tertiary outline-none hover:text-foreground"
          >
            <ChevronRightIcon className={cn("size-3.5 transition-transform duration-200", open && "rotate-90")} strokeWidth={2.6} />
          </button>
        )}
      </div>
    </div>
  )
  return (
    <div className="flex flex-col gap-px">
      {menu ? <RowMenu actions={menu}>{row}</RowMenu> : row}
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            data-sidebar-children
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.22, ease }}
            className="overflow-hidden"
          >
            {children}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

/** Section 是带标题的分组: 点击标题或按左右方向键收起或展开, 标题右侧放分组的操作. */
function Section({
  label,
  open,
  onToggle,
  action,
  children,
}: {
  label: string
  open: boolean
  onToggle: (open: boolean) => void
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="flex flex-col gap-px pt-3">
      <div className="group/section flex h-7 items-center pr-1">
        <button
          type="button"
          data-sidebar-item
          data-expanded={open}
          aria-expanded={open}
          onClick={() => onToggle(!open)}
          onKeyDown={(e) => {
            if (e.key === "ArrowRight" && !open) onToggle(true)
            else if (e.key === "ArrowLeft" && open) onToggle(false)
            else return
            e.preventDefault()
          }}
          className="inline-flex h-6 min-w-0 flex-1 cursor-default items-center gap-1 rounded-md px-2 text-left text-[12px] font-semibold text-muted-foreground outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40"
        >
          {label}
          <ChevronRightIcon
            className={cn(
              "size-3 text-tertiary opacity-0 transition-[opacity,transform] duration-200 group-hover/section:opacity-100",
              open && "rotate-90",
              !open && "opacity-100",
            )}
            strokeWidth={2.6}
          />
        </button>
        {action}
      </div>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            data-sidebar-children
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.22, ease }}
            className="flex flex-col gap-px overflow-hidden"
          >
            {children}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

function ProjectNode({
  project: p,
  detail,
  status,
  waiting,
  open,
  onToggle,
  requestListed,
}: {
  project: Project
  detail?: string
  status?: StatusResponse
  waiting: number
  open: boolean
  onToggle: (open: boolean) => void
  requestListed: boolean
}) {
  const { route, go } = useNav()
  const remove = useRemoveProject()
  const here = "project" in route && route.project === p.id
  const docs = status?.docs ?? []
  const expandable = !p.error && docs.length > 0
  const to: Route = { view: "project", project: p.id }
  const menu: Action[] = [
    ...linkActions(to, go),
    ...(expandable ? [{ label: open ? "收起" : "展开", onSelect: () => onToggle(!open) }] : []),
    { label: "复制路径", separated: true, onSelect: () => copy(p.root, "已复制路径") },
    {
      label: "移除项目",
      armed: "确认移除",
      destructive: true,
      separated: true,
      onSelect: () =>
        remove.mutate(p.id, {
          onSuccess: () => {
            if (here) go({ view: "home" })
          },
        }),
    },
  ]
  return (
    <Node
      open={open}
      expandable={expandable}
      onToggle={onToggle}
      menu={menu}
      head={
        <Item
          icon={FolderIcon}
          tone={p.error ? "destructive" : undefined}
          label={p.name}
          detail={detail}
          title={p.error ? p.error.split("\n")[0] : p.root}
          to={to}
          expanded={expandable ? open : undefined}
          // 文档行或请求行可见时由它们标出所在位置, 否则由项目行标出.
          active={here && !(route.view === "doc" && open) && !(route.view === "request" && requestListed)}
          trailing={
            // 悬停时让出位置给更多按钮.
            <span className="flex items-center gap-2 group-hover/node:invisible group-has-[[data-state=open]]/node:invisible">
              {/* 收起时项目行代为提示其中有待核对的文档. */}
              {!open && docs.some(needsReview) && <Dot />}
              <Badge count={waiting} />
              {expandable && <span className="w-4 shrink-0" />}
            </span>
          }
        />
      }
    >
      <Docs project={p.id} docs={docs} />
    </Node>
  )
}

const groups = [
  [DocKind.FLOW, "流程", WorkflowIcon],
  [DocKind.MODULE, "模块", FileTextIcon],
] as const

const needsReview = (d: DocSummary) => d.pendingCount + d.pointCount > 0

/** Docs 是展开的项目下按流程与模块分组的文档, 取自状态概况, 不为每个项目另取文档列表; 文档图标与项目名称对齐. */
function Docs({ project, docs }: { project: string; docs: DocSummary[] }) {
  const { route, go } = useNav()
  const here = "project" in route && route.project === project
  return (
    <div className="flex flex-col gap-px pb-1.5 pl-[25px]">
      {groups.map(([kind, label, Icon]) => {
        const list = docs.filter((d) => d.kind === kind)
        if (list.length === 0) return null
        return (
          <div key={kind} className="flex flex-col gap-px">
            <div className="px-2 pt-2 pb-0.5 text-[12px] font-semibold text-muted-foreground">{label}</div>
            {list.map((d) => {
              const to: Route = { view: "doc", project, kind: kindName(d.kind), id: d.id }
              return (
                <RowMenu key={d.id} actions={[...linkActions(to, go), { label: "复制引用", separated: true, onSelect: () => copy(`@${d.id}`, "已复制引用") }]}>
                  <div className="group/node">
                    <Item
                      icon={Icon}
                      label={d.title || d.id}
                      title={d.id}
                      size="sm"
                      to={to}
                      active={here && route.view === "doc" && route.id === d.id && route.kind === to.kind}
                      trailing={needsReview(d) && <Dot />}
                    />
                  </div>
                </RowMenu>
              )
            })}
          </div>
        )
      })}
    </div>
  )
}

const kindIcons: Record<InteractionKind, LucideIcon> = {
  [InteractionKind.UNSPECIFIED]: SignpostIcon,
  [InteractionKind.ASK]: SignpostIcon,
  [InteractionKind.REVIEW]: EyeIcon,
}

/** RequestItem 是待回应之下的一条请求; 有多个项目时注明所属项目. */
function RequestItem({ item: { project, request: r }, showProject }: { item: Scoped; showProject: boolean }) {
  const { route, go } = useNav()
  const to: Route = { view: "request", project: project.id, id: r.id }
  return (
    <RowMenu actions={linkActions(to, go)}>
      <div className="group/node">
        <Item
          icon={kindIcons[r.kind]}
          label={r.title || kindLabels[r.kind]}
          detail={showProject ? project.name : undefined}
          title={`${kindLabels[r.kind]} · ${project.name}`}
          size="sm"
          to={to}
          active={route.view === "request" && route.project === project.id && route.id === r.id}
        />
      </div>
    </RowMenu>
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
  expanded,
  onClick,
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
  expanded?: boolean
  onClick?: () => void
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
    // 右键菜单打开时该行保持高亮, 标出菜单作用于哪一行.
    active
      ? "bg-primary/12 dark:bg-primary/20"
      : "hover:bg-fill group-hover/node:bg-fill group-data-[state=open]/node:bg-fill group-has-[[data-state=open]]/node:bg-fill",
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
      data-expanded={expanded}
      aria-expanded={expanded}
      aria-current={active ? "page" : undefined}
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

/** Action 是行菜单中的一项; armed 是破坏性操作的确认文案, 先选一次变为确认态, 再选才执行. */
type Action = { label: string; onSelect: () => void; armed?: string; destructive?: boolean; separated?: boolean }

const copy = (text: string, done: string) => {
  void navigator.clipboard.writeText(text).then(() => toast(done))
}

/** linkActions 是链接行共有的菜单项. */
function linkActions(to: Route, go: (r: Route) => void): Action[] {
  return [
    { label: "打开", onSelect: () => go(to) },
    { label: "在新标签页中打开", onSelect: () => window.open(routeHash(to), "_blank") },
  ]
}

const menuContent =
  "z-50 min-w-44 overflow-hidden rounded-lg bg-popover/90 p-1 text-[13px] text-popover-foreground shadow-raised backdrop-blur-xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0"
const menuItem =
  "flex h-7 cursor-default items-center rounded-md px-2.5 outline-none select-none data-highlighted:bg-primary data-highlighted:text-primary-foreground"
const menuSeparator = "mx-2.5 my-1 h-px bg-border"

/** useArmed 记下处于确认态的菜单项, 菜单关闭时清除. */
function useArmed() {
  const [armed, setArmed] = useState("")
  return { armed, setArmed, onOpenChange: (o: boolean) => !o && setArmed("") }
}

/** MenuItems 把菜单项渲染进右键菜单或下拉菜单, 两者的条目组件同形. */
function MenuItems({
  actions,
  Item: MenuItem,
  Separator,
  armed,
  setArmed,
}: {
  actions: Action[]
  Item: typeof ContextMenu.Item | typeof DropdownMenu.Item
  Separator: typeof ContextMenu.Separator | typeof DropdownMenu.Separator
  armed: string
  setArmed: (label: string) => void
}) {
  return actions.map((a) => (
    <div key={a.label} className="contents">
      {a.separated && <Separator className={menuSeparator} />}
      <MenuItem
        className={cn(menuItem, a.destructive && "text-destructive", armed === a.label && "bg-destructive! text-white!")}
        onSelect={(e) => {
          if (a.armed && armed !== a.label) {
            e.preventDefault()
            setArmed(a.label)
            return
          }
          a.onSelect()
        }}
      >
        {armed === a.label ? a.armed : a.label}
      </MenuItem>
    </div>
  ))
}

/** RowMenu 是行的右键菜单, 触发元素是带 group/node 的行容器, 菜单打开期间行保持高亮. */
function RowMenu({ actions, children }: { actions: Action[]; children: ReactNode }) {
  const m = useArmed()
  // 从键盘打开时记下获得焦点的行, 关闭后焦点回到该行; 指针打开时不移动焦点, 免得留下焦点环.
  const opener = useRef<HTMLElement | null>(null)
  return (
    <ContextMenu.Root
      onOpenChange={(o) => {
        if (o) {
          const el = document.activeElement as HTMLElement | null
          opener.current = el?.hasAttribute("data-sidebar-item") ? el : null
        }
        m.onOpenChange(o)
      }}
    >
      <ContextMenu.Trigger asChild>{children}</ContextMenu.Trigger>
      <ContextMenu.Portal>
        <ContextMenu.Content
          loop
          className={menuContent}
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            opener.current?.focus()
          }}
        >
          <MenuItems actions={actions} Item={ContextMenu.Item} Separator={ContextMenu.Separator} {...m} />
        </ContextMenu.Content>
      </ContextMenu.Portal>
    </ContextMenu.Root>
  )
}

/** MoreButton 是悬停时出现的更多按钮, 菜单与右键菜单相同. */
function MoreButton({ actions }: { actions: Action[] }) {
  const m = useArmed()
  return (
    <DropdownMenu.Root onOpenChange={m.onOpenChange}>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          tabIndex={-1}
          aria-label="更多操作"
          className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground opacity-0 outline-none group-hover/node:opacity-100 hover:bg-fill hover:text-foreground data-[state=open]:opacity-100"
        >
          <EllipsisIcon className="size-4" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content loop align="start" sideOffset={4} className={menuContent} onCloseAutoFocus={(e) => e.preventDefault()}>
          <MenuItems actions={actions} Item={DropdownMenu.Item} Separator={DropdownMenu.Separator} {...m} />
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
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
