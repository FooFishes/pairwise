import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react"

import type { Route } from "@/lib/nav"

// 窗口宽于断点时侧栏常驻在内容左侧, 窄于断点时保持单栏, 侧栏从左侧滑出.
const wideQuery = "(min-width: 960px)"

// 侧栏宽度的默认值与可拖拽的范围; 拖到最小宽度以左一段距离即收起侧栏.
export const widths = { initial: 260, min: 200, max: 420, collapse: 140 }

const subscribe = (cb: () => void) => {
  const m = matchMedia(wideQuery)
  m.addEventListener("change", cb)
  return () => m.removeEventListener("change", cb)
}

/** useStored 是保存在 localStorage 中的状态, 刷新页面后保留. */
function useStored<T>(key: string, initial: T) {
  const [value, setValue] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key)
      return raw === null ? initial : (JSON.parse(raw) as T)
    } catch {
      return initial
    }
  })
  useEffect(() => localStorage.setItem(key, JSON.stringify(value)), [key, value])
  return [value, setValue] as const
}

export type SidebarState = {
  wide: boolean
  // docked 表示侧栏常驻显示, drawer 表示窄窗口下侧栏已滑出.
  docked: boolean
  drawer: boolean
  setDrawer: (open: boolean) => void
  toggle: () => void
  setDocked: (docked: boolean) => void
  width: number
  setWidth: (width: number) => void
  // open 是项目与分组的展开状态, 键为项目 ID 或以 : 开头的分组名.
  open: Record<string, boolean>
  setOpen: (key: string, open: boolean) => void
}

export const SidebarContext = createContext<SidebarState | null>(null)

export const useSidebar = () => useContext(SidebarContext)!

/** isOpen 取展开状态, 未记录时用默认值: 分组默认展开, 项目默认收起. */
export const isOpen = (open: Record<string, boolean>, key: string) => open[key] ?? key.startsWith(":")

/**
 * useSidebarState 管理侧栏: 显示与否、宽度与展开状态跨会话保留; 窄窗口下的抽屉记下滑出时的路由,
 * 进入任一视图或窗口变宽后自然收起. ⌃⌘S 切换.
 * 项目第一次成为当前项目时展开, 此后保持用户的选择; 离开项目不收起, 侧栏里的行不会因切换项目而移位.
 */
export function useSidebarState(route: Route): SidebarState {
  const wide = useSyncExternalStore(subscribe, () => matchMedia(wideQuery).matches)
  const [pinned, setPinned] = useStored("pair.sidebar", true)
  const [width, setWidth] = useStored("pair.sidebar.width", widths.initial)
  const [open, setAll] = useStored<Record<string, boolean>>("pair.sidebar.open", {})
  const setOpen = useCallback((key: string, o: boolean) => setAll((e) => ({ ...e, [key]: o })), [setAll])
  const current = "project" in route ? route.project : ""
  // 渲染期间按路由调整自身状态, 不经过 effect, 展开与进入项目落在同一帧.
  if (current && !(current in open)) setAll({ ...open, [current]: true })
  const [openedAt, setOpenedAt] = useState<Route | null>(null)
  const drawer = !wide && openedAt === route
  const setDrawer = useCallback((o: boolean) => setOpenedAt(o ? route : null), [route])
  const toggle = useCallback(() => (wide ? setPinned((p) => !p) : setDrawer(!drawer)), [wide, drawer, setDrawer, setPinned])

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

  return { wide, docked: wide && pinned, drawer, setDrawer, toggle, setDocked: setPinned, width, setWidth, open, setOpen }
}
