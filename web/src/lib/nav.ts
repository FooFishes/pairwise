import { createContext, useCallback, useContext, useEffect, useState } from "react"

import type { Doc, DocSummary } from "@/gen/pair/v1/pair_pb"
import { kindName, kindNames, splitTarget, type KindName } from "@/lib/rpc"

/** Route 是当前视图, 保存在 location.hash 中: #/doc/<kind>/<id>[/<sec>]、#/request/<id> 与 #/waiting. */
export type Route = (
  | { view: "doc"; kind: KindName; id: string; sec?: string }
  | { view: "request"; id: string }
  | { view: "waiting" }
) & {
  // seq 在每次主动跳转时递增, 重复点击同一目标也会再次定位.
  seq?: number
}

export type DocRoute = Extract<Route, { view: "doc" }>

function parseHash(): Route | null {
  const [view, a, b, c] = location.hash.replace(/^#\/?/, "").split("/").map(decodeURIComponent)
  switch (view) {
    case "doc":
      return Object.hasOwn(kindNames, a) && b ? { view, kind: a as KindName, id: b, sec: c || undefined } : null
    case "request":
      return a ? { view, id: a } : null
    case "waiting":
      return { view }
  }
  return null
}

/** routeHash 是路由在 location.hash 中的写法. */
export function routeHash(r: Route): string {
  const parts =
    r.view === "doc" ? [r.view, r.kind, r.id, r.sec] : r.view === "request" ? [r.view, r.id] : [r.view]
  return "#/" + parts.filter(Boolean).map((s) => encodeURIComponent(s!)).join("/")
}

/** routeKey 区分视图实例: 同一文档内切换区块不重建视图. */
export function routeKey(r: Route): string {
  return r.view === "doc" ? `doc/${r.kind}/${r.id}` : routeHash(r)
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
  route: Route | null
  go: (r: Route, replace?: boolean) => void
  docs: DocSummary[]
}

export const NavContext = createContext<Nav | null>(null)

export function useNav() {
  const nav = useContext(NavContext)!
  /** resolve 把 doc、doc#sec 或 doc#container/item 形式的定位路径解析为路由, 文档不存在时返回 undefined. */
  const resolve = useCallback(
    (target: string): DocRoute | undefined => {
      const [id, sec] = splitTarget(target)
      const doc = nav.docs.find((d) => d.id === id)
      return doc && { view: "doc", kind: kindName(doc.kind), id, sec: sec || undefined }
    },
    [nav.docs],
  )
  const openTarget = useCallback(
    (target: string) => {
      const r = resolve(target)
      if (r) nav.go(r)
    },
    [nav, resolve],
  )
  return { ...nav, resolve, openTarget }
}

/** DocContext 是正文所属的文档, 用于把 Mermaid 节点连到同名区块; 决策卡片正文不属于任何文档. */
export const DocContext = createContext<Doc | null>(null)

export const useDocCtx = () => useContext(DocContext)
