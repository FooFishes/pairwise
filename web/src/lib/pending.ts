import { useContext, useState } from "react"
import { toast } from "sonner"

import type { Interaction } from "@/gen/pair/v1/pair_pb"
import { NavContext, type Route } from "@/lib/nav"
import { usePending, useProject, useRespond, type Respond, type Scoped } from "@/lib/queries"

const toRoute = (s: Scoped | undefined): Route | undefined => s && { view: "request", project: s.project.id, id: s.request.id }

/** useAnswer 回应请求 r, 成功后打开下一个待回应请求, 后面没有时从头开始; 全部回应完时留在 r, 展示它的结论. */
export function useAnswer(r: Interaction) {
  const { go } = useContext(NavContext)!
  const project = useProject()
  const pending = usePending()
  const respond = useRespond()
  const answer = (v: Omit<Respond, "id" | "$typeName">, done?: () => void) => {
    if (respond.isPending) return
    const mine = (s: Scoped) => s.project.id === project && s.request.id === r.id
    const at = pending.findIndex(mine)
    const rest = pending.filter((s) => !mine(s))
    respond.mutate(
      { ...v, id: r.id },
      {
        onSuccess: () => {
          done?.()
          const next = toRoute(rest[at] ?? rest[0])
          if (!next) return
          go(next)
          toast(v.cancel ? "已取消" : "已回应", {
            description: r.title,
            action: { label: "查看", onClick: () => go({ view: "request", project, id: r.id }) },
          })
        },
      },
    )
  }
  return { answer, busy: respond.isPending }
}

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
