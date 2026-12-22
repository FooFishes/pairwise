import { toast } from "sonner"
import type { KeyboardEvent } from "react"

import { InteractionState, SectionStatus, type DocSummary, type Interaction, type Point, type Section } from "@/gen/pair/v1/pair_pb"
import { anchorId, errorText } from "@/lib/rpc"
import { clock, duration } from "@/lib/time"

/** fade 是视图内元素出现与消失的淡入淡出. */
export const fade = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
  transition: { duration: 0.15 },
}

/** hasPending 判断条目自身或其下是否有待核对条目. */
export const hasPending = (p: Point): boolean => p.pending || p.children.some(hasPending)

/** pendingPoints 数出最外层的待核对条目: 待核对条目之下不再单独计数. */
export const pendingPoints = (ps: Point[]): number => ps.reduce((n, p) => n + (p.pending ? 1 : pendingPoints(p.children)), 0)

/** isPending 判断区块是否仍需开发者核对: 待核对或带有待核对条目. */
export const isPending = (s: Section) => s.status !== SectionStatus.CONFIRMED || s.points.some(hasPending)

/** reviewCount 是一篇文档中待核对的区块与条目数. */
export const reviewCount = (d: DocSummary) => d.pendingCount + d.pointCount

/** plainTitle 去掉标题中的反引号, 用于按钮、占位文字等不能显示代码样式的位置. */
export const plainTitle = (title: string) => title.replaceAll("`", "")

/**
 * scrollToSection 定位并短暂高亮区块, 返回停止定位的函数.
 * 草图与图表载入后才有高度, 会把区块推开, 因此随版面变化重新对齐, 直到开发者操作页面.
 */
export function scrollToSection(sec: string) {
  const el = document.getElementById(anchorId(sec))
  if (!el) return
  const listening = new AbortController()
  // 开始观察时即触发一次, 首次定位也由它完成.
  const layout = new ResizeObserver(() => el.scrollIntoView({ behavior: "smooth", block: "start" }))
  const stop = () => {
    layout.disconnect()
    listening.abort()
  }
  layout.observe(el.closest(".column")!)
  for (const type of ["wheel", "touchstart", "pointerdown", "keydown"]) window.addEventListener(type, stop, { signal: listening.signal, passive: true })
  el.animate(
    [{ boxShadow: "0 0 0 2px color-mix(in oklch, var(--primary) 35%, transparent)" }, { boxShadow: "0 0 0 2px transparent" }],
    { duration: 1600, easing: "ease-out" },
  )
  return stop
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

// Spotlight 式浮层的外观, 切换器与添加项目共用.
export const dialogOverlay =
  "fixed inset-0 z-50 bg-black/20 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 dark:bg-black/50"
export const dialogContent =
  "fixed top-[12vh] left-1/2 z-50 w-[min(36rem,calc(100%-1.5rem))] -translate-x-1/2 overflow-hidden rounded-2xl bg-popover/80 shadow-[0_0_0_0.5px_rgb(0_0_0/0.12),0_24px_60px_rgb(0_0_0/0.22)] backdrop-blur-2xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.98] data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] dark:shadow-[0_0_0_0.5px_rgb(255_255_255/0.12),0_24px_60px_rgb(0_0_0/0.6)]"
// dialogRow 是不显示选中态的条目, dialogItem 在其上加选中高亮; 子元素经 group/item 跟随选中态变色.
export const dialogRow = "flex h-10 cursor-default items-center gap-2.5 rounded-lg px-2.5 text-[14px]"
export const dialogItem = `group/item ${dialogRow} data-[selected=true]:bg-primary data-[selected=true]:text-primary-foreground`
export const dialogHeading =
  "[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-[12px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"

/**
 * copyLater 把稍后才取得的文字写入剪贴板. 写入要在点击的当下发起, 内容以 Promise 交给 ClipboardItem,
 * 否则等内容返回后点击已失效, Safari 会拒绝写入. 取内容失败时提示其原因.
 */
export async function copyLater(text: Promise<string>, done: string) {
  try {
    await navigator.clipboard.write([new ClipboardItem({ "text/plain": text.then((t) => new Blob([t], { type: "text/plain" })) })])
    toast(done)
  } catch {
    const err: unknown = await text.then(
      () => undefined,
      (e: unknown) => e,
    )
    toast.error(err ? errorText(err) : "无法写入剪贴板")
  }
}

/** copy 把文字写入剪贴板并提示. */
export function copy(text: string, done: string) {
  navigator.clipboard.writeText(text).then(
    () => toast(done),
    () => toast.error("无法写入剪贴板"),
  )
}
