import type { DocSummary } from "@/gen/pair/v1/pair_pb"
import { docRefs, groupDocs, type Ref } from "@/lib/graph"

export type Point = { x: number; y: number }
export type Box = Point & { width: number; height: number }

export type MapLayout = {
  width: number
  height: number
  cards: Map<string, Box>
  // 键为分组名称, 没有分组的文档为空串; 没有任何分组时为空表.
  groups: Map<string, Box>
  refs: Ref[]
}

export const card = { width: 224, height: 44, row: 26, foot: 8 }

// 分组内卡片的间距与留白, 以及分组之间给连线留出的空隙.
const gap = 10
const pad = { x: 14, top: 44, bottom: 14 }
const between = { x: 88, y: 48 }

/** columns 把一组卡片依次放进最短的一列; 一列约放八张, 没有分组时排成接近正方形. */
function columns(docs: DocSummary[], detail: boolean, grouped: boolean) {
  const n = grouped ? Math.ceil(docs.length / 8) : Math.ceil(Math.sqrt(docs.length))
  const step = card.width + (grouped ? gap : between.x)
  const heights = Array<number>(n).fill(0)
  const cards = docs.map((d) => {
    const height = card.height + (detail && d.sections.length > 0 ? d.sections.length * card.row + card.foot : 0)
    const col = heights.indexOf(Math.min(...heights))
    const box = { x: col * step, y: heights[col], width: card.width, height }
    heights[col] += height + gap
    return { id: d.id, box }
  })
  return { cards, width: n * step - (step - card.width), height: Math.max(...heights) - gap }
}

/**
 * layoutMap 把每个分组排成一栏, 分组按名称从左到右; 每行放几栏, 取在 canvas 中显示得最大的一种.
 * 位置只取决于分组与文档的顺序, 移动一篇文档时其余卡片大多留在原处. detail 为真时卡片列出区块.
 */
export function layoutMap(docs: DocSummary[], detail: boolean, canvas: { width: number; height: number }): MapLayout {
  const groups = groupDocs(docs)
  const grouped = groups.some((g) => g.name !== "")
  const frame = grouped ? pad : { x: 0, top: 0, bottom: 0 }
  const parts = groups.map((g) => ({ name: g.name, ...columns(g.docs, detail, grouped) }))

  const arrange = (perRow: number) => {
    const cards = new Map<string, Box>()
    const boxes = new Map<string, Box>()
    let width = 0
    let y = 0
    for (let i = 0; i < parts.length; i += perRow) {
      const row = parts.slice(i, i + perRow)
      let x = 0
      let height = 0
      for (const p of row) {
        const box = { x, y, width: p.width + 2 * frame.x, height: p.height + frame.top + frame.bottom }
        if (grouped) boxes.set(p.name, box)
        for (const c of p.cards) cards.set(c.id, { ...c.box, x: x + frame.x + c.box.x, y: y + frame.top + c.box.y })
        x += box.width + between.x
        height = Math.max(height, box.height)
      }
      width = Math.max(width, x - between.x)
      y += height + between.y
    }
    return { width, height: y - between.y, cards, groups: boxes }
  }
  // 放大有上限, 各种排法都能完整显示时取每行更多的一种.
  const scale = (l: { width: number; height: number }) => Math.min(1, canvas.width / l.width, canvas.height / l.height)
  const best = parts.map((_, i) => arrange(parts.length - i)).reduce((a, b) => (scale(b) > scale(a) * 1.05 ? b : a))
  return { ...best, refs: docRefs(docs) }
}

/** refCurve 连接两张卡片: 从相对的一侧出入, 上下相叠的卡片都从右侧出入. */
export function refCurve(from: Box, fromY: number, to: Box, toY: number): string {
  const overlap = from.x < to.x + to.width && to.x < from.x + from.width
  const forward = to.x >= from.x
  const x1 = overlap || forward ? from.x + from.width : from.x
  const x2 = overlap ? to.x + to.width : forward ? to.x : to.x + to.width
  const bend = overlap ? 36 : Math.max(36, Math.min(140, Math.abs(x2 - x1) / 2))
  const c1 = overlap || forward ? x1 + bend : x1 - bend
  const c2 = overlap ? x2 + bend : forward ? x2 - bend : x2 + bend
  return `M${x1},${fromY}C${c1},${fromY} ${c2},${toY} ${x2},${toY}`
}
