import { useContext, useState } from "react"

import { NavContext, type Route } from "@/lib/nav"
import { usePending, type Scoped } from "@/lib/queries"

const toRoute = (s: Scoped | undefined): Route | undefined => s && { view: "request", project: s.project.id, id: s.request.id }

/**
 * usePendingNav 在全部项目的待回应请求间前后切换, 顺序与侧栏的待回应列表一致.
 * 当前请求回应后离开列表时记住它原来的位置, 下一个就是补到这个位置上的请求; 不在请求视图时下一个是列表第一项.
 */
export function usePendingNav() {
  const { route, go } = useContext(NavContext)!
  const pending = usePending()
  const at = route.view === "request" ? route : undefined
  const key = at ? `${at.project}/${at.id}` : ""
  const index = at ? pending.findIndex((s) => s.project.id === at.project && s.request.id === at.id) : -1
  // 渲染期间按列表调整记下的位置, 不经过 effect.
  const [slot, setSlot] = useState<{ key: string; index: number }>()
  if (index >= 0 && (slot?.key !== key || slot.index !== index)) setSlot({ key, index })
  const gap = index < 0 && key && slot?.key === key ? slot.index : undefined

  const prev = toRoute(index >= 0 ? pending[index - 1] : gap !== undefined ? pending[gap - 1] : undefined)
  const next = toRoute(index >= 0 ? pending[index + 1] : pending[gap ?? 0])
  return {
    index,
    total: pending.length,
    prev: prev && (() => go(prev)),
    next: next && (() => go(next)),
  }
}
