import { createContext, useMemo } from "react"

import { NoteState, type Note, type NotePlace, type Point } from "@/gen/pair/v1/pair_pb"
import { useNotes } from "@/lib/queries"

/** NoteAt 是意见的位置: target 为 doc、doc#sec 或 doc#sec/sub; point 是条目哈希; sketch 与 num 指草图及其中的元素. */
export type NoteAt = { target: string; point?: string; sketch?: boolean; num?: number }

/** placeLabel 是意见位置的简短说法: 文档与区块, 以及草图或条目. */
export function placeLabel(p: NotePlace | undefined): { where: string; what: string } {
  if (!p) return { where: "", what: "" }
  const where = [p.docTitle || p.doc, p.sectionTitle].filter(Boolean).join(" › ")
  let what = ""
  if (p.sketch) what = `草图「${p.sketchTitle}」${p.num > 0 ? `中的 (${p.num})` : ""}`
  else if (p.quote) what = p.quote
  return { where, what }
}

/** useQueued 是当前项目中还没有送出的意见, 按写下的顺序排列. */
export function useQueued(): Note[] {
  const notes = useNotes().data?.notes
  return useMemo(() => notes?.filter((n) => n.state === NoteState.QUEUED).reverse() ?? none, [notes])
}

const none: Note[] = []

/** PointNotes 把区块中未送出的意见交给各条目, 键为条目哈希. */
export const PointNotes = createContext<Map<string, Note[]>>(new Map())

/** useSectionNotes 把落在一个区块中的意见按条目分组; rest 是落在整个区块、草图或已变化的条目上的意见. */
export function useSectionNotes(doc: string, sec: string, points: Point[]): { byPoint: Map<string, Note[]>; rest: Note[] } {
  const queued = useQueued()
  return useMemo(() => {
    const hashes = new Set<string>()
    const walk = (ps: Point[]) => ps.forEach((p) => (hashes.add(p.hash), walk(p.children)))
    walk(points)
    const byPoint = new Map<string, Note[]>()
    const rest: Note[] = []
    for (const n of queued) {
      const p = n.place
      if (p?.doc !== doc || p.section !== sec) continue
      if (p.point && hashes.has(p.point)) byPoint.set(p.point, [...(byPoint.get(p.point) ?? []), n])
      else rest.push(n)
    }
    return { byPoint, rest }
  }, [queued, doc, sec, points])
}
