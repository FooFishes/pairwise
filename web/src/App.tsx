import { useEffect, useMemo, useRef, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { toast } from "sonner"

import { AppBar } from "@/components/app-bar"
import { DocView, type Filter } from "@/components/doc-view"
import { ProjectsView } from "@/components/projects-view"
import { RequestView } from "@/components/request-view"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { WaitingView } from "@/components/waiting-view"
import { DocKind, InteractionState } from "@/gen/pair/v1/pair_pb"
import { NavContext, routeKey, useHashRoute, useNav, type Nav, type Route } from "@/lib/nav"
import { ProjectContext, scopedKey, useAllRequests, useDocs, useEvents, usePending, useProject, useProjects, useRequests } from "@/lib/queries"
import { errorText, kindLabels, kindName } from "@/lib/rpc"

export default function App() {
  const connected = useEvents()
  const [route, go] = useHashRoute()
  const nav = useMemo<Nav>(() => ({ route, go }), [route, go])
  return (
    <NavContext value={nav}>
      {/* 顶栏随当前路由所属的项目; 视图各自携带项目, 见 View. */}
      <ProjectContext value={"project" in route ? route.project : ""}>
        <Shell connected={connected} />
      </ProjectContext>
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

  // 切换视图时回到顶部; 同一文档内定位区块由文档视图自行滚动.
  const key = routeKey(route)
  useEffect(() => {
    scroller.current?.scrollTo({ top: 0 })
  }, [key])

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <AppBar connected={connected} />
      <main ref={scroller} className="min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-gutter:stable]">
        <AnimatePresence mode="wait" initial={false}>
          <motion.div
            key={key}
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.22, ease: [0.25, 0.1, 0.25, 1] }}
            className={`mx-auto flex min-h-full w-full max-w-[44rem] flex-col px-4 pt-5 ${route.view === "request" ? "pb-0" : "pb-24"}`}
          >
            <View route={route} filter={filter} setFilter={setFilter} />
          </motion.div>
        </AnimatePresence>
      </main>
    </div>
  )
}

/**
 * View 按路由渲染视图. 路由经属性传入而不取自 NavContext: 切换视图时退场中的旧视图保留旧属性,
 * 内容与所属项目都不随新路由变化, 否则退场动画期间挂载的新内容会让退场无法结束.
 */
function View({ route, filter, setFilter }: { route: Route; filter: Filter; setFilter: (f: Filter) => void }) {
  if (route.view === "home") return <ProjectsView />
  if (route.view === "waiting") return <WaitingView />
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
          全部项目
        </Button>
      </div>
    )
  }
  switch (route.view) {
    case "project":
      return <ProjectEntry />
    case "doc":
      return <DocView route={route} filter={filter} setFilter={setFilter} />
    case "request":
      return <RequestView id={route.id} />
  }
}

/** ProjectEntry 是进入项目时的默认视图: 项目只有一条等待中的请求时直接打开它, 否则打开第一篇文档; 没有文档而有多条请求时进入等待列表. */
function ProjectEntry() {
  const { go } = useNav()
  const project = useProject()
  const docs = useDocs()
  const requests = useRequests()

  useEffect(() => {
    if (!docs.data || !requests.data) return
    const pending = requests.data.filter((r) => r.state === InteractionState.PENDING)
    if (pending.length === 1) return go({ view: "request", project, id: pending[0].id }, true)
    const first = [DocKind.MODULE, DocKind.FLOW].map((k) => docs.data.find((d) => d.kind === k)).find(Boolean)
    if (first) return go({ view: "doc", project, kind: kindName(first.kind), id: first.id }, true)
    if (pending.length > 1) go({ view: "waiting" }, true)
  }, [docs.data, requests.data, project, go])

  const error = docs.error ?? requests.error
  if (error) return <p className="py-24 text-center text-[15px] text-muted-foreground">{errorText(error).split("\n")[0]}</p>
  if (docs.data?.length === 0) return <p className="py-24 text-center text-[15px] text-muted-foreground">暂无文档</p>
  return (
    <div className="flex flex-col gap-3 pt-1">
      <Skeleton className="h-8 w-52" />
      <Skeleton className="h-4 w-64" />
      <Skeleton className="mt-6 h-44 rounded-2xl" />
    </div>
  )
}
