import { createContext, useContext, useMemo, useState, type CSSProperties, type DragEvent, type MouseEvent } from "react"
import { ChevronRightIcon, GripVerticalIcon, PencilIcon } from "lucide-react"
import { cn } from "cn"

import { BlockView, Markdown } from "@/components/blocks"
import { NoteButton, NoteList } from "@/components/note"
import { Plate, PlateLink } from "@/components/plate"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { BlockKind, PointOp, PointPart, type Point } from "@/gen/pair/v1/pair_pb"
import { ValueEditContext } from "@/lib/choice"
import { PointNotes } from "@/lib/notes"
import { useEditPoint } from "@/lib/queries"
import { hasPending } from "@/lib/ui"
import { useLink } from "@/lib/sketch"

type Shared = {
  // target 为空时只读: 不提供接受、移除与改值.
  target?: string
  // pendingOnly 只显示待核对条目及其上级.
  pendingOnly?: boolean
  // expanded 展开全部下级: 区块待核对时, 收起的细则容易没看过就被确认.
  expanded?: boolean
}

// 规则与表格行开头的编号 (3): 去掉后画成圆形数字. 表格行的编号在第一个单元格开头.
const numRe = /^(\|\s*)?\(\d+\)[ \t]*/

/** rowCells 按未转义的竖线拆出表格行的单元格. */
function rowCells(row: string): string[] {
  return row.trim().replace(/^\|/, "").replace(/(?<!\\)\|$/, "").split(/(?<!\\)\|/)
}

/** rowTable 给单独的表格行补上分隔线, 使其按表格渲染. */
function rowTable(row: string): string {
  return `${row.trimEnd()}\n|${" --- |".repeat(rowCells(row).length)}`
}

// 表格的每一行是一个单独渲染的条目, 列宽由表头条目按整张表统一算出, 各行才能对齐.
// cols 是除最后一列外各列的宽度 (px), 最后一列占满剩余宽度.
const TableContext = createContext<number[] | null>(null)

// 单元格的字号 13px, 左右内边距各 10px; 一列最宽 280px, 超出时换行.
const cellFont = 13
const cellPad = 20
const colMax = 280

/** cellWidth 估算单元格文字的宽度: 全角字符按一个字宽, 其余按等宽字体的字宽. */
function cellWidth(cell: string): number {
  const text = cell
    .trim()
    .replace(numRe, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[`*{}\\]/g, "")
  let em = 0
  for (const ch of text) em += /[\u2e80-\uffef]/.test(ch) ? 1 : 0.62
  return Math.ceil(em * cellFont) + cellPad
}

/** tableCols 取表头与各行中每一列最宽的单元格, 得出除最后一列外各列的宽度. */
function tableCols(rows: string[]): number[] {
  const cols: number[] = []
  for (const row of rows) {
    rowCells(row).forEach((cell, i) => {
      cols[i] = Math.min(colMax, Math.max(cols[i] ?? 0, cellWidth(cell)))
    })
  }
  return cols.slice(0, -1)
}

/** gridCols 把列宽写成网格的列定义. shift 抵消这一行相对表头正文的左侧偏移, 使第二列起各行对齐. */
function gridCols(cols: number[], shift: number): string {
  // 窄屏下各列合计不超过 70% 的宽度, 给最后一列留出位置.
  const cap = Math.floor(70 / cols.length)
  return [...cols.map((w, i) => `min(${w - (i === 0 ? shift : 0)}px, ${cap}%)`), "minmax(0, 1fr)"].join(" ")
}

// 可以移动的条目: 列表项或表格行, 只在同一层相邻的同类条目之间移动; 与 internal/doc 的 Movable 一致.
const moveKind = (p: Point) => (p.row ? 1 : p.marker ? 2 : 0)

function movable(ps: Point[], i: number): [number, number] {
  const k = moveKind(ps[i])
  if (k === 0) return [i, i]
  let from = i
  let to = i
  while (from > 0 && moveKind(ps[from - 1]) === k) from--
  while (to < ps.length - 1 && moveKind(ps[to + 1]) === k) to++
  return [from, to]
}

/** Drag 是一层条目内的拖动状态: 被拖动的条目, 以及将要放下的位置 (插在 over 条目之前或之后). */
type Drag = {
  from: number | null
  over: { index: number; after: boolean } | null
  start: (i: number) => void
  hover: (i: number, after: boolean) => void
  drop: () => void
  end: () => void
  allowed: (i: number) => boolean
}

const DragContext = createContext<Drag | null>(null)

/** useDrag 管理一层条目的拖动排序, 放下时以移动后的下标调用 move. */
function useDrag(points: Point[], move: ((p: Point, to: number) => void) | null): Drag | null {
  const [from, setFrom] = useState<number | null>(null)
  const [over, setOver] = useState<Drag["over"]>(null)
  if (!move) return null
  const range = from === null ? null : movable(points, from)
  return {
    from,
    over,
    start: (i) => setFrom(i),
    hover: (i, after) => setOver((o) => (o?.index === i && o.after === after ? o : { index: i, after })),
    allowed: (i) => range !== null && i >= range[0] && i <= range[1],
    drop: () => {
      if (from !== null && over) {
        const slot = over.after ? over.index + 1 : over.index
        const to = slot > from ? slot - 1 : slot
        if (to !== from) move(points[from], to)
      }
      setFrom(null)
      setOver(null)
    },
    end: () => {
      setFrom(null)
      setOver(null)
    },
  }
}

/** Outline 把区块正文画成大纲: 要点在上, 细则收在其下; 待核对条目可逐条接受或移除, 可改的值可就地改写. */
export function Outline({ points, className, ...shared }: Shared & { points: Point[]; className?: string }) {
  const edit = useEditPoint()
  const { target } = shared
  // 只显示待核对条目时, 看到的不是完整的一层, 不提供拖动排序.
  const drag = useDrag(
    points,
    target && !shared.pendingOnly ? (p, to) => edit.mutate({ target, point: p.hash, op: PointOp.MOVE, to }) : null,
  )
  const visible = shared.pendingOnly ? points.filter(hasPending) : points
  // 按位置而非哈希取 key: 条目内容变化后保留展开状态.
  const node = (p: Point, className?: string) => {
    const i = points.indexOf(p)
    return (
      <Node key={i} point={p} index={i} movable={drag !== null && movable(points, i).join() !== `${i},${i}`} className={className} {...shared} />
    )
  }
  // 相邻列表项的间距与列表行距一致, 其余按段落间距.
  const list = (ps: Point[]) => ps.map((p, i) => node(p, i > 0 ? (p.marker && ps[i - 1].marker ? "mt-3" : "mt-4") : undefined))
  // 草图引用与同一单元的规则是同一层的条目: 带编号的规则排在图旁, 其余规则接在后面; 小节的单元在小节标题的下级中.
  const at = visible.findIndex((p) => p.block?.kind === BlockKind.SKETCH)
  const sketch = visible[at]
  const beside = sketch ? visible.slice(at + 1).filter((p) => p.num > 0 && !p.row) : []
  return (
    <DragContext value={drag}>
      <div className={cn("flex flex-col", className)}>
        {sketch ? (
          <>
            {list(visible.slice(0, at))}
            <div className={at > 0 ? "mt-4" : undefined}>
              <PlateLink>
                <Plate figure={node(sketch)} rules={beside.map((p) => ({ n: String(p.num), node: node(p) }))} />
              </PlateLink>
            </div>
            <div className="mt-6 flex flex-col empty:hidden">{list(visible.slice(at + 1).filter((p) => !beside.includes(p)))}</div>
          </>
        ) : (
          list(visible)
        )}
      </div>
    </DragContext>
  )
}

function Node({
  point: p,
  index,
  movable: canMove,
  className,
  target,
  pendingOnly,
  expanded,
}: Shared & { point: Point; index: number; movable: boolean; className?: string }) {
  const edit = useEditPoint()
  const link = useLink()
  const drag = useContext(DragContext)
  const [editing, setEditing] = useState(false)
  // 小节标题带锚点, 改文字可能改掉锚点; 只有文字条目可以原位改写.
  const heading = p.part === PointPart.HEADING
  const textual = p.block?.kind === BlockKind.MARKDOWN && !heading
  const over = drag?.over?.index === index && drag.from !== null && drag.from !== index ? drag.over : null
  const onDragOver = (e: DragEvent) => {
    if (!drag || drag.from === null || !drag.allowed(index)) return
    e.preventDefault()
    e.stopPropagation()
    const r = e.currentTarget.getBoundingClientRect()
    drag.hover(index, e.clientY > r.top + r.height / 2)
  }
  const num = p.num > 0 ? String(p.num) : ""
  const lit = num !== "" && link?.n === num
  const has = p.children.length > 0
  // 表头条目为自己与下级的各行提供列宽.
  const inherited = useContext(TableContext)
  const cols = useMemo(
    () =>
      p.children.some((c) => c.row)
        ? // 表头条目的原文是表头行加分隔线, 只取表头行.
          tableCols([(p.block?.markdown ?? "").split("\n")[0], ...p.children.filter((c) => c.row).map((c) => c.block?.markdown ?? "")])
        : null,
    [p],
  )
  // 表头条目用自己算出的列宽, 表格行用表头提供的列宽; 其余条目不是表格.
  const table = cols ?? (p.row ? inherited : null)
  // 表头正文的起点比下级各行靠左 2px; 带编号的行再靠右一个圆形数字与间距的宽度.
  const shift = (cols ? -2 : 0) + (num ? 22 : 0)
  const notes = useContext(PointNotes)
  const noted = (q: Point): boolean => q.children.some((c) => notes.has(c.hash) || noted(c))
  const flagged = expanded || hasPending(p) || noted(p)
  // 标题、加粗或冒号引出的分组默认展开, 列表项的细则默认收起; 区块待核对、其下出现待核对条目或意见时展开.
  const [open, setOpen] = useState(flagged || (has && p.marker === ""))
  const [seen, setSeen] = useState(flagged)
  if (flagged !== seen) {
    setSeen(flagged)
    if (flagged) setOpen(true)
  }
  // 单行文字按内容取宽, 操作紧跟在文字之后; 多行内容、表格与图占满整行, 操作排在行尾.
  const compact = textual && !table && !editing && !p.block!.markdown.trim().includes("\n")
  // 接受与移除跟在文字之后; 图与带类型的块占满整行, 窄屏的文字也需要整行宽度, 这时放在下方.
  const drawn = p.block?.kind !== BlockKind.MARKDOWN
  const act = (op: PointOp) => target && edit.mutate({ target, point: p.hash, op })
  const verdict = target && !editing && p.pending && (
    <>
      <Button variant="gray" size="sm" className="h-6 px-2 text-[12px]" disabled={edit.isPending} onClick={() => act(PointOp.REMOVE)}>
        移除
      </Button>
      <Button variant="tinted" size="sm" className="h-6 px-2 text-[12px]" disabled={edit.isPending} onClick={() => act(PointOp.ACCEPT)}>
        接受
      </Button>
    </>
  )
  const toggle = (e: MouseEvent) => {
    // 链接、按钮、可改的值、图表平移与选中文字都不算折叠操作.
    if ((e.target as Element).closest("a, button, var, [role=radio], .mermaid-canvas") || !getSelection()?.isCollapsed) return
    setOpen((v) => !v)
  }
  return (
    <div
      data-node
      className={cn(
        // 拖动把手只在悬停的这一条上出现, 不连带它的上级与下级.
        "relative [&:hover:not(:has([data-node]:hover))>[data-grip]]:opacity-100",
        p.pending && "before:absolute before:inset-y-0 before:-left-2.5 before:w-0.5 before:rounded-full before:bg-pending",
        drag?.from === index && "opacity-40",
        className,
      )}
      // 细则说的是上级规则所指的元素, 悬停在细则上时同样高亮.
      onMouseEnter={num ? () => link?.set(num, "rule") : undefined}
      onMouseLeave={num ? () => link?.set(null, "rule") : undefined}
      onDragOver={onDragOver}
      onDrop={(e) => {
        if (!drag || drag.from === null) return
        e.preventDefault()
        e.stopPropagation()
        drag.drop()
      }}
    >
      {over && (
        // 放下位置的指示线.
        <span className={cn("pointer-events-none absolute inset-x-0 z-10 h-0.5 rounded-full bg-primary", over.after ? "-bottom-[7px]" : "-top-[7px]")} />
      )}
      {canMove && (
        <span
          draggable
          data-grip
          aria-label="拖动以调整顺序"
          className="absolute top-0.5 -left-[22px] flex h-5 w-4 cursor-grab items-center justify-center text-tertiary opacity-0 transition-opacity hover:text-muted-foreground active:cursor-grabbing [@media(hover:none)]:hidden"
          onDragStart={(e) => {
            e.stopPropagation()
            e.dataTransfer.effectAllowed = "move"
            // Firefox 只在带数据时才开始拖动.
            e.dataTransfer.setData("text/plain", p.hash)
            // 拖动时的影像取整行.
            const row = e.currentTarget.parentElement
            if (row) e.dataTransfer.setDragImage(row, 24, 12)
            drag?.start(index)
          }}
          onDragEnd={() => drag?.end()}
        >
          <GripVerticalIcon className="size-3.5" />
        </span>
      )}
      <div
        className={cn(
          "group/head relative flex items-baseline gap-1.5 rounded-md transition-colors duration-150",
          lit && "-mx-1.5 bg-primary/10 px-1.5",
        )}
        onClick={has ? toggle : undefined}
      >
        {has ? (
          <button
            type="button"
            aria-expanded={open}
            aria-label={open ? "收起" : "展开"}
            className={cn(
              "-mx-0.5 flex w-4 shrink-0 justify-center rounded-[5px] text-[15px] text-tertiary outline-none hover:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/40",
              // 小节标题的箭头放在左侧留白里, 标题与正文左对齐.
              heading && "absolute -left-4",
            )}
            onClick={() => setOpen((v) => !v)}
          >
            {/* 零宽字符提供基线, 图标与首行文字对齐. */}
            &#8203;
            {/* 展开时平时只显示列表标记, 悬停或获得焦点时换成箭头. */}
            {open && !num && p.marker && <span className="group-focus-within/head:hidden group-hover/head:hidden [@media(hover:none)]:hidden">{p.marker}</span>}
            <ChevronRightIcon
              className={cn(
                "size-3.5 self-center transition-transform duration-200",
                open && "rotate-90 group-focus-within/head:block group-hover/head:block [@media(hover:hover)]:hidden",
              )}
              strokeWidth={2.4}
            />
          </button>
        ) : (
          // 带编号的条目没有下级时留出箭头的位置, 各条编号对齐.
          (num || p.marker) && !p.row && <span className="w-3 shrink-0 text-center text-[15px] whitespace-nowrap text-tertiary tabular-nums">{!num && p.marker}</span>
        )}
        {num && (
          // 圆形数字与首行文字的基线对齐.
          <span
            className={cn(
              "flex size-4 shrink-0 translate-y-[2px] items-center justify-center self-start rounded-full text-[10px] leading-none font-medium tabular-nums transition-colors duration-150",
              lit ? "bg-primary text-primary-foreground" : "bg-muted text-muted-foreground",
            )}
          >
            {num}
          </span>
        )}
        <div className={cn("min-w-0", !compact && "flex-1")}>
          {editing ? (
            <TextEditor
              point={p}
              onDone={(text) => {
                setEditing(false)
                if (text !== null && target) edit.mutate({ target, point: p.hash, op: PointOp.SET_TEXT, text })
              }}
            />
          ) : p.block?.kind === BlockKind.MARKDOWN ? (
            <ValueEditContext
              value={
                target
                  ? (index, oldValue, value) => edit.mutateAsync({ target, point: p.hash, op: PointOp.SET_VALUE, index, oldValue, value })
                  : null
              }
            >
              <div
                style={table ? ({ "--cols": gridCols(table, shift) } as CSSProperties) : undefined}
                className={cn(
                  table &&
                    "[&_table]:grid [&_table]:w-full [&_table]:[grid-template-columns:var(--cols)] [&_thead]:contents [&_tr]:contents [&_th]:min-w-0 [&_th]:[overflow-wrap:anywhere]",
                )}
              >
                {p.row ? (
                  // 表格行单独成条目: 补上分隔线渲染成一行表格.
                  <Markdown text={rowTable(p.block.markdown.replace(numRe, "$1"))} className="[&_th]:font-normal [&_th]:text-foreground" />
                ) : (
                  <Markdown text={num ? p.block.markdown.replace(numRe, "") : p.block.markdown} />
                )}
              </div>
            </ValueEditContext>
          ) : (
            p.block && <BlockView block={p.block} />
          )}
        </div>
        {has && !open && <span className="shrink-0 text-[12px] text-muted-foreground tabular-nums">{p.children.length}</span>}
        {!drawn && <div className="-my-1 flex shrink-0 gap-1 self-start pt-0.5 pl-1.5 empty:hidden max-sm:hidden">{verdict}</div>}
        {target && !editing && p.block?.kind !== BlockKind.SKETCH && (
          // 草图的标题栏有自己的写意见入口, 可以点选到元素, 这里不再重复.
          // 悬停时出现. 占用文字之后的空余宽度, 空余不足时向左盖住文字的末尾, 不挤动正文; 触屏设备没有悬停, 始终显示并占位.
          <div
            className={cn(
              "-ml-1.5 flex h-6 justify-end self-start opacity-0 transition-opacity duration-150 group-focus-within/head:opacity-100 group-hover/head:opacity-100 has-[[data-state=open]]:opacity-100 [@media(hover:none)]:ml-0 [@media(hover:none)]:w-auto [@media(hover:none)]:shrink-0 [@media(hover:none)]:basis-auto [@media(hover:none)]:opacity-100",
              // 前面有接受与移除时给图标留出位置, 不盖住它们.
              p.pending && !drawn ? cn("sm:shrink-0", compact && "grow") : compact ? "min-w-0 flex-1" : "w-0",
            )}
          >
            <div className={cn("mr-auto flex shrink-0 items-center gap-1 bg-card pl-2", !p.pending && "shadow-[-10px_0_8px_var(--card)]")}>
              <NoteButton at={{ target, point: p.hash }} className="size-6" />
              {textual && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button variant="ghost" size="icon-sm" aria-label="改写" className="size-6" onClick={() => setEditing(true)}>
                      <PencilIcon />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>改写</TooltipContent>
                </Tooltip>
              )}
            </div>
          </div>
        )}
      </div>
      {verdict && <div className={cn("flex gap-1 pt-2", !drawn && "pl-5 sm:hidden")}>{verdict}</div>}
      <NoteList notes={notes.get(p.hash) ?? []} className="pt-2 pl-5" />
      {has && (
        <div className={cn("grid transition-[grid-template-rows] duration-200", open ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
          {/* 收起时裁掉内容; 左右留出余量, 不裁掉待核对条目的色条. */}
          <div className={cn("-mx-3 min-h-0 px-3", !open && "invisible overflow-hidden")} inert={!open}>
            {/* 待核对条目整体待核对, 其下不再逐条筛选. */}
            <TableContext value={cols}>
              <Outline points={p.children} target={target} pendingOnly={pendingOnly && !p.pending} expanded={expanded} className={cn("pt-3", num ? "pl-[34px]" : !heading && "pl-5", p.marker && !p.row && "text-muted-foreground [&_.md]:text-[14px]")} />
            </TableContext>
          </div>
        </div>
      )}
    </div>
  )
}

/**
 * TextEditor 原位改写条目自身的文字: 规则开头的编号不参与编辑, 保存时原样补回.
 * 回车保存, Shift+回车换行, Esc 放弃; 失焦时保存. onDone 收到新文字, 放弃或未改动时为 null.
 */
function TextEditor({ point: p, onDone }: { point: Point; onDone: (text: string | null) => void }) {
  const src = p.block!.markdown
  // 表格行整行编辑; 规则去掉开头的编号.
  const prefix = p.row ? "" : (src.match(numRe)?.[0] ?? "")
  const [text, setText] = useState(src.slice(prefix.length).trimEnd())
  const finish = (save: boolean) => {
    const next = text.trim()
    onDone(save && next && next !== src.slice(prefix.length).trim() ? prefix + next : null)
  }
  return (
    <Textarea
      autoFocus
      value={text}
      onChange={(e) => setText(e.target.value)}
      onFocus={(e) => e.currentTarget.select()}
      onBlur={() => finish(true)}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault()
          finish(false)
        } else if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
          e.preventDefault()
          finish(true)
        }
      }}
      className="-mx-1.5 -my-1 min-h-0 rounded-md px-1.5 py-1 text-[15px] leading-6"
    />
  )
}
