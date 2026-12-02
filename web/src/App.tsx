import { useEffect, useMemo, useRef, useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { toast } from "sonner"

import { AppBar } from "@/components/app-bar"
import { DocView, type Filter } from "@/components/doc-view"
import { RequestView } from "@/components/request-view"
import { WaitingView } from "@/components/waiting-view"
import { DocKind } from "@/gen/pair/v1/pair_pb"
import { NavContext, routeKey, useHashRoute, type Nav, type Route } from "@/lib/nav"
import { useDocs, useEvents, usePending, useRequests } from "@/lib/queries"
import { kindLabels, kindName } from "@/lib/rpc"

export default function App() {
  const connected = useEvents()
  const [route, go] = useHashRoute()
  const docs = useDocs()
  const requests = useRequests()
  const pending = usePending()
  const [filter, setFilter] = useState<Filter>("all")
  const scroller = useRef<HTMLDivElement>(null)

  // 首次打开且地址未指定视图时: 只有一条等待中的请求直接打开它, 多条进入等待列表, 否则打开第一篇文档.
  useEffect(() => {
    if (route || !docs.data || !requests.data) return
    if (pending.length === 1) return go({ view: "request", id: pending[0].id }, true)
    if (pending.length > 1) return go({ view: "waiting" }, true)
    const first = [DocKind.MODULE, DocKind.FLOW].map((k) => docs.data.find((d) => d.kind === k)).find(Boolean)
    go(first ? { view: "doc", kind: kindName(first.kind), id: first.id } : { view: "waiting" }, true)
  }, [route, docs.data, requests.data, pending, go])

  // 新的等待请求以通知提示, 可一键打开; 页面标题带等待数.
  const seen = useRef<Set<string> | null>(null)
  useEffect(() => {
    if (!requests.data) return
    const ids = new Set(pending.map((r) => r.id))
    if (seen.current) {
      for (const r of pending) {
        if (seen.current.has(r.id) || (route?.view === "request" && route.id === r.id)) continue
        toast(`新的${kindLabels[r.kind]}请求`, {
          description: r.title,
          action: { label: "查看", onClick: () => go({ view: "request", id: r.id }) },
        })
      }
    }
    seen.current = ids
    document.title = pending.length > 0 ? `(${pending.length}) Pairwise` : "Pairwise"
  }, [requests.data, pending, route, go])

  // 切换视图时回到顶部; 同一文档内定位区块由文档视图自行滚动.
  const key = route ? routeKey(route) : ""
  useEffect(() => {
    scroller.current?.scrollTo({ top: 0 })
  }, [key])

  const nav = useMemo<Nav>(() => ({ route, go, docs: docs.data ?? [] }), [route, go, docs.data])

  return (
    <NavContext value={nav}>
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
              className={`mx-auto flex min-h-full w-full max-w-[44rem] flex-col px-4 pt-5 ${route?.view === "request" ? "pb-0" : "pb-24"}`}
            >
              {route && <View route={route} filter={filter} setFilter={setFilter} />}
            </motion.div>
          </AnimatePresence>
        </main>
      </div>
    </NavContext>
  )
}

function View({ route, filter, setFilter }: { route: Route; filter: Filter; setFilter: (f: Filter) => void }) {
  switch (route.view) {
    case "doc":
      return <DocView route={route} filter={filter} setFilter={setFilter} />
    case "request":
      return <RequestView id={route.id} />
    case "waiting":
      return <WaitingView />
  }
}
