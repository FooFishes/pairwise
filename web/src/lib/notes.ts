import type { NotePlace } from "@/gen/pair/v1/pair_pb"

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
