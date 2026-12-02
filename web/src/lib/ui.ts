import type { KeyboardEvent } from "react"

import { InteractionState, SectionStatus, type Interaction, type Section } from "@/gen/pair/v1/pair_pb"
import { anchorId } from "@/lib/rpc"
import { clock, duration } from "@/lib/time"

/** fade 是视图内元素出现与消失的淡入淡出. */
export const fade = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
  transition: { duration: 0.15 },
}

/** isPending 判断区块是否仍需开发者核对: 待核对或带有假设. */
export const isPending = (s: Section) => s.status !== SectionStatus.CONFIRMED || s.assumptions.length > 0

/** scrollToSection 定位并短暂高亮区块. */
export function scrollToSection(sec: string) {
  const el = document.getElementById(anchorId(sec))
  if (!el) return
  el.scrollIntoView({ behavior: "smooth", block: "start" })
  el.animate(
    [{ boxShadow: "0 0 0 2px color-mix(in oklch, var(--primary) 35%, transparent)" }, { boxShadow: "0 0 0 2px transparent" }],
    { duration: 1600, easing: "ease-out" },
  )
}

/** submitOnModEnter 让多行输入框以 ⌘↩ 提交. */
export const submitOnModEnter = (submit: () => void) => (e: KeyboardEvent) => {
  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
    e.preventDefault()
    submit()
  }
}

/** requestMeta 是请求的宿主、会话与时间. */
export function requestMeta(r: Interaction, now: number): [string, string][] {
  const items: [string, string][] = [["宿主", r.session?.client || "未知宿主"]]
  if (r.session?.id) items.push(["会话", r.session.id])
  if (r.state === InteractionState.PENDING) items.push(["已等待", duration(now - Number(r.createdAt))])
  else items.push(["结束于", clock(Number(r.closedAt))])
  return items
}
