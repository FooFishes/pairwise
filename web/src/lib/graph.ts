import { SectionStatus, type DocSummary, type SectionSummary } from "@/gen/pair/v1/pair_pb"
import { splitTarget } from "@/lib/rpc"

/** DocGroup 是一个分组及其中的文档; name 为空时是没有分组的文档. */
export type DocGroup = { name: string; docs: DocSummary[] }

/** groupDocs 按分组归类文档: 分组按名称排列, 没有分组的文档在最后. */
export function groupDocs(docs: DocSummary[]): DocGroup[] {
  const by = Map.groupBy(docs, (d) => d.group)
  return [...by]
    .map(([name, docs]) => ({ name, docs }))
    .sort((a, b) => (a.name === "" ? 1 : b.name === "" ? -1 : a.name.localeCompare(b.name, "zh")))
}

/** groupNames 是已有的分组名称. */
export const groupNames = (docs: DocSummary[]) => groupDocs(docs).flatMap((g) => (g.name ? [g.name] : []))

// 分组的颜色按分组的顺序取用, 避开表示状态的橙、绿、红; 分组同时以名称标出, 不只靠颜色区分.
const tints = ["#0a84ff", "#af52de", "#30b0c7", "#5e5ce6", "#a2845e", "#ff6fa5"]
export const groupTint = (groups: DocGroup[], name: string) =>
  name === "" ? "var(--muted-foreground)" : tints[groups.findIndex((g) => g.name === name) % tints.length]

/** Ref 是一处引用: from 与 to 是文档 ID, 区块 ID 为空时指前言区或整篇文档. */
export type Ref = { from: string; fromSec: string; to: string; toSec: string }

/** docRefs 列出文档之间的全部引用, 不含文档对自身的引用与解析不到的引用. */
export function docRefs(docs: DocSummary[]): Ref[] {
  const known = new Set(docs.map((d) => d.id))
  return docs.flatMap((d) => {
    const refs = d.sections.flatMap((s) =>
      s.refs.map((r) => {
        const [to, toSec] = splitTarget(r)
        return { from: d.id, fromSec: s.id, to, toSec }
      }),
    )
    // 只在前言区出现的引用不属于任何区块.
    const inPreamble = d.refs.filter((id) => !refs.some((r) => r.to === id)).map((to) => ({ from: d.id, fromSec: "", to, toSec: "" }))
    return [...refs, ...inPreamble].filter((r) => r.to !== d.id && known.has(r.to))
  })
}

export type SectionState = "confirmed" | "partial" | "pending"

/** sectionState 是区块的核对进度: 已确认而带有待核对条目时为 partial. */
export const sectionState = (s: SectionSummary): SectionState =>
  s.status !== SectionStatus.CONFIRMED ? "pending" : s.pointCount > 0 ? "partial" : "confirmed"

export const stateNames: Record<SectionState, string> = { confirmed: "已确认", partial: "有待核对条目", pending: "待核对" }

// 核对进度画成填满的轨道: 已确认填满, 待核对是空轨道, 已确认而带有待核对条目时后一半为橙色.
export const stateFill: Record<SectionState, string> = {
  confirmed: "bg-confirmed",
  partial: "bg-[linear-gradient(to_right,var(--confirmed)_50%,var(--pending)_50%)]",
  pending: "bg-muted",
}
