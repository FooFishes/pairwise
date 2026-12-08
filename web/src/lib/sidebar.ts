import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react"

import type { Route } from "@/lib/nav"

// 窗口宽于断点时侧栏常驻在内容左侧, 窄于断点时保持单栏, 侧栏从左侧滑出.
const wideQuery = "(min-width: 960px)"
const storeKey = "pair.sidebar"

const subscribe = (cb: () => void) => {
  const m = matchMedia(wideQuery)
  m.addEventListener("change", cb)
  return () => m.removeEventListener("change", cb)
}

export type SidebarState = {
  wide: boolean
  // docked 表示侧栏常驻显示, drawer 表示窄窗口下侧栏已滑出.
  docked: boolean
  drawer: boolean
  setDrawer: (open: boolean) => void
  toggle: () => void
  // expanded 是各项目的展开状态, 抽屉收起或侧栏隐藏后保留.
  expanded: Record<string, boolean>
  setExpanded: (project: string, open: boolean) => void
}

export const SidebarContext = createContext<SidebarState | null>(null)

export const useSidebar = () => useContext(SidebarContext)!

/**
 * useSidebarState 管理侧栏: 宽窗口下的显示与否跨会话保留; 窄窗口下的抽屉记下滑出时的路由,
 * 进入任一视图或窗口变宽后自然收起. ⌃⌘S 切换.
 * 项目第一次成为当前项目时展开, 此后保持用户的选择; 离开项目不收起, 侧栏里的行不会因切换项目而移位.
 */
export function useSidebarState(route: Route): SidebarState {
  const wide = useSyncExternalStore(subscribe, () => matchMedia(wideQuery).matches)
  const [pinned, setPinned] = useState(() => localStorage.getItem(storeKey) !== "hidden")
  const [expanded, setAll] = useState<Record<string, boolean>>({})
  const setExpanded = useCallback((project: string, open: boolean) => setAll((e) => ({ ...e, [project]: open })), [])
  const current = "project" in route ? route.project : ""
  // 渲染期间按路由调整自身状态, 不经过 effect, 展开与进入项目落在同一帧.
  if (current && !(current in expanded)) setAll({ ...expanded, [current]: true })
  const [openedAt, setOpenedAt] = useState<Route | null>(null)
  const drawer = !wide && openedAt === route
  const setDrawer = useCallback((open: boolean) => setOpenedAt(open ? route : null), [route])
  const toggle = useCallback(() => (wide ? setPinned((p) => !p) : setDrawer(!drawer)), [wide, drawer, setDrawer])

  useEffect(() => localStorage.setItem(storeKey, pinned ? "shown" : "hidden"), [pinned])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === "s" && e.metaKey && e.ctrlKey) {
        e.preventDefault()
        toggle()
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [toggle])

  return { wide, docked: wide && pinned, drawer, setDrawer, toggle, expanded, setExpanded }
}
