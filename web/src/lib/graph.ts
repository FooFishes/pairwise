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
