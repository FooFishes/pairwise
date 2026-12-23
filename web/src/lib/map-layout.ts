import type { ElkExtendedEdge, ElkNode } from "elkjs/lib/elk-api"

import type { DocSummary } from "@/gen/pair/v1/pair_pb"
import { docRefs, groupDocs, type Ref } from "@/lib/graph"

export type Point = { x: number; y: number }
export type Box = Point & { width: number; height: number }

/** Link 是两篇文档之间的全部引用: forward 是 a 引用 b 的处数, backward 是 b 引用 a 的处数. */
export type Link = { id: string; a: string; b: string; forward: number; backward: number; points: Point[] }

export type Direction = "RIGHT" | "DOWN"

export type MapLayout = {
  direction: Direction
  width: number
  height: number
  cards: Map<string, Box>
  // 键为分组名称, 没有分组的文档为空串; 没有任何分组时为空表.
  groups: Map<string, Box>
  links: Link[]
  refs: Ref[]
}

export const card = { width: 236, height: 78, head: 46, row: 26, foot: 8 }

const cardHeight = (d: DocSummary, detail: boolean) =>
  detail && d.sections.length > 0 ? card.head + d.sections.length * card.row + card.foot : card.height

/** pairUp 把方向相反的引用合成一条连线, 互相引用的两篇文档之间只画一条. */
function pairUp(refs: Ref[]): Omit<Link, "points">[] {
  const links = new Map<string, Omit<Link, "points">>()
  for (const r of refs) {
    const back = links.get(`${r.to}>${r.from}`)
    if (back) {
      back.backward++
      continue
    }
    const id = `${r.from}>${r.to}`
    const link = links.get(id) ?? { id, a: r.from, b: r.to, forward: 0, backward: 0 }
    link.forward++
    links.set(id, link)
  }
  return [...links.values()]
}

/**
 * layoutMap 用 ELK 的分层布局排布文档: 分组是容器, 连线正交走线并绕开卡片. detail 为真时卡片列出区块.
 * 没有指定 direction 时, 自左向右与自上而下各排一次, 取在 canvas 中显示得更大的一种.
 */
export async function layoutMap(
  docs: DocSummary[],
  detail: boolean,
  canvas: { width: number; height: number },
  direction?: Direction,
): Promise<MapLayout> {
  if (direction) return arrange(docs, detail, direction)
  const both = await Promise.all((["RIGHT", "DOWN"] as const).map((d) => arrange(docs, detail, d)))
  const scale = (l: MapLayout) => Math.min(canvas.width / l.width, canvas.height / l.height)
  return scale(both[1]) > scale(both[0]) ? both[1] : both[0]
}

async function arrange(docs: DocSummary[], detail: boolean, direction: Direction): Promise<MapLayout> {
  const { default: ELK } = await import("elkjs/lib/elk.bundled.js")
  const refs = docRefs(docs)
  const links = pairUp(refs)
  const groups = groupDocs(docs)
  const grouped = groups.some((g) => g.name !== "")
  const leaf = (d: DocSummary): ElkNode => ({ id: `d:${d.id}`, width: card.width, height: cardHeight(d, detail) })
  const root: ElkNode = await new ELK().layout({
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": direction,
      "elk.hierarchyHandling": "INCLUDE_CHILDREN",
      "elk.edgeRouting": "ORTHOGONAL",
      "elk.json.edgeCoords": "ROOT",
      "elk.json.shapeCoords": "ROOT",
      "elk.padding": "[top=0,left=0,bottom=0,right=0]",
      "elk.aspectRatio": "1.9",
      "elk.spacing.nodeNode": "28",
      "elk.spacing.edgeNode": "18",
      "elk.spacing.edgeEdge": "12",
      "elk.spacing.componentComponent": "40",
      "elk.layered.spacing.nodeNodeBetweenLayers": "64",
      "elk.layered.spacing.edgeNodeBetweenLayers": "20",
      "elk.layered.nodePlacement.strategy": "NETWORK_SIMPLEX",
      "elk.layered.considerModelOrder.strategy": "PREFER_EDGES",
      // 循环引用按文档的顺序断开: 移动一篇文档时, 其余卡片大多留在原处.
      "elk.layered.cycleBreaking.strategy": "MODEL_ORDER",
    },
    children: grouped
      ? groups.map((g) => ({
          id: `g:${g.name}`,
          layoutOptions: { "elk.padding": "[top=46,left=18,bottom=18,right=18]" },
          children: g.docs.map(leaf),
        }))
      : docs.map(leaf),
    edges: links.map((l): ElkExtendedEdge => ({ id: l.id, sources: [`d:${l.a}`], targets: [`d:${l.b}`] })),
  })
  const box = (n: ElkNode): Box => ({ x: n.x!, y: n.y!, width: n.width!, height: n.height! })
  const cards = new Map<string, Box>()
  const boxes = new Map<string, Box>()
  for (const n of root.children ?? []) {
    if (n.id.startsWith("g:")) boxes.set(n.id.slice(2), box(n))
    for (const c of n.id.startsWith("g:") ? n.children! : [n]) cards.set(c.id.slice(2), box(c))
  }
  const routes = new Map(root.edges?.map((e) => [e.id, (e as ElkExtendedEdge).sections?.[0]]))
  return {
    direction,
    width: root.width!,
    height: root.height!,
    cards,
    groups: boxes,
    links: links.map((l) => {
      const s = routes.get(l.id)
      return { ...l, points: s ? [s.startPoint, ...(s.bendPoints ?? []), s.endPoint] : [] }
    }),
    refs,
  }
}

/** roundedPath 把正交折线画成圆角折线. */
export function roundedPath(points: Point[], radius = 10): string {
  if (points.length === 0) return ""
  const toward = (p: Point, q: Point, r: number): Point => {
    const len = Math.hypot(q.x - p.x, q.y - p.y) || 1
    const t = Math.min(r, len / 2) / len
    return { x: p.x + (q.x - p.x) * t, y: p.y + (q.y - p.y) * t }
  }
  let d = `M${points[0].x},${points[0].y}`
  for (let i = 1; i < points.length - 1; i++) {
    const from = toward(points[i], points[i - 1], radius)
    const to = toward(points[i], points[i + 1], radius)
    d += `L${from.x},${from.y}Q${points[i].x},${points[i].y} ${to.x},${to.y}`
  }
  const end = points[points.length - 1]
  return d + `L${end.x},${end.y}`
}

/** midpoint 是折线按长度的中点, 用来放引用处数. */
export function midpoint(points: Point[]): Point {
  const lens = points.slice(1).map((p, i) => Math.hypot(p.x - points[i].x, p.y - points[i].y))
  let rest = lens.reduce((a, b) => a + b, 0) / 2
  for (const [i, len] of lens.entries()) {
    if (rest <= len) {
      const t = len ? rest / len : 0
      return { x: points[i].x + (points[i + 1].x - points[i].x) * t, y: points[i].y + (points[i + 1].y - points[i].y) * t }
    }
    rest -= len
  }
  return points[0]
}

/** refCurve 连接两张卡片中的区块行: 从相对的一侧出入, 上下相叠的卡片都从右侧出入. */
export function refCurve(from: Box, fromY: number, to: Box, toY: number): string {
  const overlap = from.x < to.x + to.width && to.x < from.x + from.width
  const forward = to.x >= from.x
  const x1 = overlap || forward ? from.x + from.width : from.x
  const x2 = overlap ? to.x + to.width : forward ? to.x : to.x + to.width
  const bend = Math.max(36, Math.min(140, Math.abs(x2 - x1) / 2))
  const c1 = overlap || forward ? x1 + bend : x1 - bend
  const c2 = overlap ? x2 + bend : forward ? x2 - bend : x2 + bend
  return `M${x1},${fromY}C${c1},${fromY} ${c2},${toY} ${x2},${toY}`
}
