import { useEffect, useMemo, useRef, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { toast } from "sonner"

import { AppBar } from "@/components/app-bar"
import { DocView, type Filter } from "@/components/doc-view"
import { ChangesView } from "@/components/changes-view"
import { CheckView } from "@/components/check-view"
import { MapView } from "@/components/map-view"
import { NotesView } from "@/components/notes-view"
import { OverviewView } from "@/components/overview-view"
import { ProjectTabs } from "@/components/project-tabs"
import { RequestView } from "@/components/request-view"
import { Sidebar } from "@/components/sidebar"
import { Button } from "@/components/ui/button"
import { SettingsView } from "@/components/settings-view"
import { TodoView } from "@/components/todo-view"
import { isTab, NavContext, routeKey, useHashRoute, useNav, type Nav, type Route, type Tab, type TabRoute } from "@/lib/nav"
import { useKeydown } from "@/lib/keys"
import { ProjectContext, scopedKey, useAllRequests, useEvents, usePending, useProjects, useUndo } from "@/lib/queries"
import { kindLabels } from "@/lib/rpc"
import { SidebarContext, useSidebarState } from "@/lib/sidebar"

export default function App() {
  const connected = useEvents()
  const [route, go] = useHashRoute()
  const nav = useMemo<Nav>(() => ({ route, go }), [route, go])
  const sidebar = useSidebarState(route)
  return (
    <NavContext value={nav}>
      <SidebarContext value={sidebar}>
        {/* 顶栏随当前路由所属的项目; 视图各自携带项目, 见 View. */}
        <ProjectContext value={"project" in route ? route.project : ""}>
          <Shell connected={connected} />
        </ProjectContext>
      </SidebarContext>
    </NavContext>
  )
}

function Shell({ connected }: { connected: boolean }) {
  const { route, go } = useNav()
  const loaded = useAllRequests().data !== undefined
  const pending = usePending()
  const [filter, setFilter] = useState<Filter>("all")
  const scroller = useRef<HTMLDivElement>(null)

  // 新的等待请求以通知提示, 可一键打开; 页面标题带等待数. 全部项目的请求取回之前不提示, 已在等待的请求不算新请求.
  const seen = useRef<Set<string> | null>(null)
  useEffect(() => {
    if (!loaded) return
    if (seen.current) {
      for (const s of pending) {
        const { project, request: r } = s
        if (seen.current.has(scopedKey(s))) continue
        if (route.view === "request" && route.project === project.id && route.id === r.id) continue
        toast(`新的${kindLabels[r.kind]}请求`, {
          description: (
            <span className="flex min-w-0 items-center gap-2">
              <span className="shrink-0 font-medium">{project.name}</span>
              <span className="h-3 w-px shrink-0 bg-border" />
              <span className="truncate">{r.title}</span>
            </span>
          ),
          action: { label: "查看", onClick: () => go({ view: "request", project: project.id, id: r.id }) },
        })
      }
    }
    seen.current = new Set(pending.map(scopedKey))
    document.title = pending.length > 0 ? `(${pending.length}) Pairwise` : "Pairwise"
  }, [loaded, pending, route, go])

  // ⌘Z 撤销最近一次写入; 输入框与编辑器中仍是撤销输入.
  const undo = useUndo()
  useKeydown((e) => {
    if (e.key !== "z" || !(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return
    if ((e.target as Element).closest?.("input, textarea, [contenteditable=true]")) return
    if (undo()) e.preventDefault()
  })

  // 切换视图时回到顶部; 同一文档内定位区块由文档视图自行滚动.
  const key = routeKey(route)
  useEffect(() => {
    scroller.current?.scrollTo({ top: 0 })
  }, [key])

  // 侧栏与内容各自滚动, 侧栏在路由切换的动画之外, 不随视图重建.
  return (
    <div className="flex h-dvh overflow-hidden">
      <Sidebar />
      <div className="flex min-w-0 flex-1 flex-col">
        <AppBar connected={connected} />
        <main ref={scroller} className="min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-gutter:stable]">
          <AnimatePresence mode="wait" initial={false}>
            <motion.div
              // 项目的各标签页共用页头, 切换标签时只换页头之下的内容, 见 ProjectPages.
              key={isTab(route) ? route.project : key}
              {...enter}
              className={isTab(route) ? "flex min-h-full flex-col pt-5" : `column flex min-h-full flex-col pt-5 ${route.view === "request" ? "pb-0" : "pb-24"}`}
            >
              <View route={route} filter={filter} setFilter={setFilter} />
            </motion.div>
          </AnimatePresence>
        </main>
      </div>
    </div>
  )
}

// enter 是视图进入与离开的过渡.
const enter = {
  initial: { opacity: 0, y: 8 },
  animate: { opacity: 1, y: 0 },
  exit: { opacity: 0, transition: { duration: 0.1 } },
  transition: { duration: 0.22, ease: [0.25, 0.1, 0.25, 1] },
} as const

/** ProjectPages 是项目的五个标签页: 页头常驻, 其下的内容随标签切换; 地图占满余下的主区. */
function ProjectPages({ route }: { route: TabRoute }) {
  const map = route.view === "map"
  return (
    <>
      <div className="column">
        <ProjectTabs tab={route.view} />
      </div>
      <AnimatePresence mode="wait" initial={false}>
        <motion.div key={route.view} {...enter} className={map ? "relative mt-4 min-h-96 flex-1" : "column pb-24"}>
          {map ? (
            // 主区以最小高度撑满, 百分比高度取不到, 地图以绝对定位占满余下的空间.
            <div className="absolute inset-0">
              <MapView />
            </div>
          ) : (
            pages[route.view as Exclude<Tab, "map">]
          )}
        </motion.div>
      </AnimatePresence>
    </>
  )
}

const pages = {
  project: <OverviewView />,
  changes: <ChangesView />,
  notes: <NotesView />,
  check: <CheckView />,
}

/**
 * View 按路由渲染视图. 路由经属性传入而不取自 NavContext: 切换视图时退场中的旧视图保留旧属性,
 * 内容与所属项目都不随新路由变化, 否则退场动画期间挂载的新内容会让退场无法结束.
 */
function View({ route, filter, setFilter }: { route: Route; filter: Filter; setFilter: (f: Filter) => void }) {
  if (route.view === "home") return <TodoView />
  if (route.view === "settings") return <SettingsView />
  return (
    <ProjectContext value={route.project}>
      <ProjectView route={route} filter={filter} setFilter={setFilter} />
    </ProjectContext>
  )
}

/** ProjectView 是项目内的视图: 项目未登记或打不开时说明原因, 不让各视图各自报错. */
function ProjectView({
  route,
  filter,
  setFilter,
}: {
  route: Extract<Route, { project: string }>
  filter: Filter
  setFilter: (f: Filter) => void
}) {
  const { go } = useNav()
  const projects = useProjects()
  const project = projects.data?.find((p) => p.id === route.project)
  if (projects.data && (!project || project.error)) {
    return (
      <div className="flex flex-col items-center gap-3 py-24 text-center">
        <p className="text-[15px] text-muted-foreground">{project ? project.error.split("\n")[0] : "未找到该项目"}</p>
        <Button variant="tinted" onClick={() => go({ view: "home" })}>
          待办
        </Button>
      </div>
    )
  }
  if (isTab(route)) return <ProjectPages route={route} />
  if (route.view === "doc") return <DocView route={route} filter={filter} setFilter={setFilter} />
  return <RequestView id={route.id} />
}
