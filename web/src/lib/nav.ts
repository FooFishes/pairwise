import { createContext, useCallback, useContext, useEffect, useState } from "react"

import type { Doc } from "@/gen/pair/v1/pair_pb"
import { useDocs, useProject } from "@/lib/queries"
import { kindName, kindNames, splitTarget, type KindName } from "@/lib/rpc"

/**
 * Route 是当前视图, 保存在 location.hash 中: #/ 是全部项目的待办, #/settings 是设置,
 * 项目内的视图以 #/p/<project> 开头: 其后为空时是项目总览 (文档之间的关系与正在工作的会话), /map 是占满主区的文档地图,
 * /changes 是 Agent 的改动, /notes 是意见队列, /check 是校验结果, 其余是 /doc/<kind>/<id>[/<sec>] 或 /request/<id>.
 */
export type Route = (
  | { view: "home" }
  | { view: "settings" }
  | { view: "project"; project: string }
  | { view: "map"; project: string }
  | { view: "changes"; project: string }
  | { view: "notes"; project: string }
  | { view: "check"; project: string }
  | { view: "doc"; project: string; kind: KindName; id: string; sec?: string }
  | { view: "request"; project: string; id: string }
) & {
  // seq 在每次主动跳转时递增, 重复点击同一目标也会再次定位.
  seq?: number
}

export type DocRoute = Extract<Route, { view: "doc" }>

/** Tab 是项目的标签页: 总览、地图、改动、意见与校验. */
export type Tab = "project" | "map" | "changes" | "notes" | "check"
export type TabRoute = Extract<Route, { view: Tab }>

export const isTab = (r: Route): r is TabRoute => "project" in r && r.view !== "doc" && r.view !== "request"

function parseHash(): Route {
  const [head, project, view, a, b, c] = location.hash.replace(/^#\/?/, "").split("/").map(decodeURIComponent)
  if (head === "settings") return { view: head }
  if (head !== "p" || !project) return { view: "home" }
  if (view === "doc" && Object.hasOwn(kindNames, a) && b) return { view, project, kind: a as KindName, id: b, sec: c || undefined }
  if (view === "request" && a) return { view, project, id: a }
  if (view === "map" || view === "changes" || view === "notes" || view === "check") return { view, project }
  return { view: "project", project }
}

/** routeHash 是路由在 location.hash 中的写法. */
export function routeHash(r: Route): string {
  const parts =
    r.view === "home"
      ? []
      : r.view === "settings"
        ? [r.view]
        : r.view === "project"
          ? ["p", r.project]
          : r.view === "doc"
            ? ["p", r.project, r.view, r.kind, r.id, r.sec]
            : r.view === "request"
              ? ["p", r.project, r.view, r.id]
              : ["p", r.project, r.view]
  return "#/" + parts.filter(Boolean).map((s) => encodeURIComponent(s!)).join("/")
}

/** routeKey 区分视图实例: 同一文档内切换区块不重建视图. */
export function routeKey(r: Route): string {
  return r.view === "doc" ? `p/${r.project}/doc/${r.kind}/${r.id}` : routeHash(r)
}

let seq = 0

export function useHashRoute() {
  const [route, setRoute] = useState(parseHash)
  useEffect(() => {
    const onChange = () => setRoute(parseHash())
    window.addEventListener("hashchange", onChange)
    return () => window.removeEventListener("hashchange", onChange)
  }, [])
  const go = useCallback((r: Route, replace = false) => {
    const hash = routeHash(r)
    if (replace) history.replaceState(null, "", hash)
    else if (location.hash !== hash) history.pushState(null, "", hash)
    setRoute({ ...r, seq: ++seq })
  }, [])
  return [route, go] as const
}

export type Nav = {
  route: Route
  go: (r: Route, replace?: boolean) => void
}

export const NavContext = createContext<Nav | null>(null)

export function useNav() {
  const nav = useContext(NavContext)!
  const project = useProject()
  const { data: docs = none } = useDocs()
  /** resolve 把 doc、doc#sec 或 doc#container/item 形式的定位路径解析为当前项目内的路由, 文档不存在时返回 undefined. */
  const resolve = useCallback(
    (target: string): DocRoute | undefined => {
      const [id, sec] = splitTarget(target)
      const doc = docs.find((d) => d.id === id)
      return doc && { view: "doc", project, kind: kindName(doc.kind), id, sec: sec || undefined }
    },
    [docs, project],
  )
  const openTarget = useCallback(
    (target: string) => {
      const r = resolve(target)
      if (r) nav.go(r)
    },
    [nav, resolve],
  )
  return { ...nav, docs, resolve, openTarget }
}

const none: never[] = []

/** DocContext 是正文所属的文档, 草图与意见据此定位; 决策卡片正文不属于任何文档. */
export const DocContext = createContext<Doc | null>(null)

export const useDocCtx = () => useContext(DocContext)
