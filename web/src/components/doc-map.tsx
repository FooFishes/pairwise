import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from "react"
import { AnimatePresence, motion } from "motion/react"
import { select } from "d3-selection"
import "d3-transition"
import { zoom as d3zoom, zoomIdentity, type D3ZoomEvent, type ZoomBehavior } from "d3-zoom"
import { FileTextIcon, MinusIcon, PlusIcon, ScanIcon, WorkflowIcon, XIcon } from "lucide-react"
import { cn } from "cn"

import { Capsule, Segmented } from "@/components/kit"
import { SectionStrip } from "@/components/section-strip"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DocKind, type DocSummary } from "@/gen/pair/v1/pair_pb"
import { groupDocs, groupTint, sectionState, stateFill, stateNames, type Ref } from "@/lib/graph"
import { card, layoutMap, midpoint, refCurve, roundedPath, type Box, type MapLayout } from "@/lib/map-layout"
import { useNav } from "@/lib/nav"
import { useProject, useSetGroup } from "@/lib/queries"
import { kindName } from "@/lib/rpc"
import { fade, reviewCount } from "@/lib/ui"

type Detail = "docs" | "sections"

/** Focus 是指针所在或选中的文档, sec 非空时只看这个区块的引用. */
type Focus = { doc: string; sec?: string }

const PAD = 32
// 宽画布下详情面板连同边距占去的宽度.
const PANEL = 332

/**
 * DocMap 是文档地图: 每篇文档一张卡片, 分组是容器, 连线是文档之间的引用. 可以缩放与平移;
 * 悬停时突出相关的文档, 点击时列出区块与引用, 拖动卡片到另一个分组即改变分组.
 */
export function DocMap({ docs, busy, className }: { docs: DocSummary[]; busy: Set<string>; className?: string }) {
  const { go } = useNav()
  const project = useProject()
  const setGroup = useSetGroup()
  const [detail, setDetail] = useState<Detail>("docs")
  const [layout, setLayout] = useState<MapLayout & { detail: Detail }>()
  const drawn = useRef<MapLayout & { detail: Detail }>(undefined)
  const [hover, setHover] = useState<Focus>()
  const [selected, setSelected] = useState<string>()
  const [scale, setScale] = useState(1)
  const [drag, setDrag] = useState<{ id: string; dx: number; dy: number; over?: string }>()
  const canvas = useRef<HTMLDivElement>(null)
  const stage = useRef<HTMLDivElement>(null)
  const behavior = useRef<ZoomBehavior<HTMLDivElement, unknown>>(null)
  const transform = useRef(zoomIdentity)
  // 开发者缩放或平移之后, 版面变化不再自动适应画布.
  const moved = useRef(false)

  const byId = useMemo(() => new Map(docs.map((d) => [d.id, d])), [docs])
  const groups = useMemo(() => groupDocs(docs), [docs])

  useEffect(() => {
    let alive = true
    const { clientWidth: width, clientHeight: height } = canvas.current!
    // 文档变化后保持原来的方向, 移动一篇文档不会让整张图改变走向; 切换明细时重新选择.
    const direction = drawn.current?.detail === detail ? drawn.current.direction : undefined
    void layoutMap(docs, detail === "sections", { width, height }, direction).then((l) => {
      if (!alive) return
      drawn.current = { ...l, detail }
      setLayout(drawn.current)
    })
    return () => {
      alive = false
    }
  }, [docs, detail])

  const fit = useCallback(
    (animate: boolean) => {
      const c = canvas.current
      if (!c || !layout || !behavior.current) return
      const k = Math.min(1.1, (c.clientWidth - 2 * PAD) / layout.width, (c.clientHeight - 2 * PAD) / layout.height)
      const t = zoomIdentity.translate((c.clientWidth - layout.width * k) / 2, (c.clientHeight - layout.height * k) / 2).scale(k)
      const s = select(c)
      behavior.current.transform(animate ? (s.transition().duration(280) as never) : s, t)
      moved.current = false
    },
    [layout],
  )

  useEffect(() => {
    const c = canvas.current!
    const z = d3zoom<HTMLDivElement, unknown>()
      .scaleExtent([0.15, 2.5])
      .filter((e: MouseEvent | TouchEvent | WheelEvent) => {
        if (e.type === "wheel") return e.ctrlKey || (e as WheelEvent).metaKey
        if (e.type === "dblclick") return false
        if ("touches" in e) return true
        return e.button === 0 && !(e.target as Element).closest("[data-card], button")
      })
      .on("zoom", (e: D3ZoomEvent<HTMLDivElement, unknown>) => {
        transform.current = e.transform
        stage.current!.style.transform = `translate(${e.transform.x}px,${e.transform.y}px) scale(${e.transform.k})`
        c.style.setProperty("--x", `${e.transform.x}px`)
        c.style.setProperty("--y", `${e.transform.y}px`)
        c.style.setProperty("--dot", `${24 * e.transform.k}px`)
        setScale(e.transform.k)
        if (e.sourceEvent) moved.current = true
      })
    behavior.current = z
    const s = select(c)
    s.call(z)
    // 普通滚轮平移, 按住 ⌘ 或 Ctrl 时缩放.
    const pan = (e: WheelEvent) => {
      if (e.ctrlKey || e.metaKey) return
      e.preventDefault()
      moved.current = true
      z.translateBy(s, -e.deltaX / transform.current.k, -e.deltaY / transform.current.k)
    }
    c.addEventListener("wheel", pan, { passive: false })
    return () => {
      s.on(".zoom", null)
      c.removeEventListener("wheel", pan)
    }
  }, [])

  // 首次排布与切换明细后适应画布; 画布大小变化时, 没有手动移动过才重新适应.
  const shape = layout && `${layout.detail}/${layout.width}/${layout.height}`
  useEffect(() => fit(false), [shape]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const ro = new ResizeObserver(() => !moved.current && fit(false))
    ro.observe(canvas.current!)
    return () => ro.disconnect()
  }, [fit])

  // 选中的卡片会被详情面板盖住时, 把它平移到面板左侧.
  const pick = (id: string) => {
    setSelected(id)
    const c = canvas.current!
    const b = layout?.cards.get(id)
    if (!b || c.clientWidth < 720) return
    const t = transform.current
    const hidden = t.applyX(b.x + b.width) - (c.clientWidth - PANEL - PAD)
    if (hidden <= 0) return
    moved.current = true
    behavior.current!.translateBy(select(c).transition().duration(280) as never, -hidden / t.k, 0)
  }

  const open = (id: string, sec?: string) => go({ view: "doc", project, kind: kindName(byId.get(id)!.kind), id, sec })

  // 拖动卡片: 移动超过几个像素才算拖动, 否则是点击. 触摸时卡片不可拖动, 单指用于平移.
  const startDrag = (e: ReactPointerEvent, id: string) => {
    if (e.button !== 0 || e.pointerType !== "mouse" || !layout?.groups.size) return
    const start = { x: e.clientX, y: e.clientY }
    let last: string | undefined
    let active = false
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - start.x
      const dy = ev.clientY - start.y
      if (!active && Math.hypot(dx, dy) < 5) return
      active = true
      const r = canvas.current!.getBoundingClientRect()
      const [x, y] = transform.current.invert([ev.clientX - r.left, ev.clientY - r.top])
      last = [...layout.groups].find(([, b]) => x >= b.x && x <= b.x + b.width && y >= b.y && y <= b.y + b.height)?.[0]
      setDrag({ id, dx: dx / transform.current.k, dy: dy / transform.current.k, over: last })
    }
    const up = () => {
      removeEventListener("pointermove", move)
      removeEventListener("pointerup", up)
      removeEventListener("pointercancel", up)
      if (!active) return
      // 拖动结束时浏览器仍会触发一次点击, 吞掉它.
      addEventListener("click", (ev) => ev.stopPropagation(), { capture: true, once: true })
      // 放进另一个分组时卡片停在松手的位置, 写入后从这里移到新的位置; 否则退回原处.
      if (last !== undefined && last !== byId.get(id)!.group) setGroup.mutate({ ids: [id], group: last }, { onSettled: () => setDrag(undefined) })
      else setTimeout(() => setDrag(undefined), 0)
    }
    addEventListener("pointermove", move)
    addEventListener("pointerup", up)
    addEventListener("pointercancel", up)
  }

  const focus = drag ? undefined : (hover ?? (selected && byId.has(selected) ? { doc: selected } : undefined))
  const refs = layout?.refs ?? []
  const touches = (r: Ref) =>
    !!focus &&
    ((r.from === focus.doc && (!focus.sec || r.fromSec === focus.sec)) || (r.to === focus.doc && (!focus.sec || r.toSec === focus.sec)))
  const related = new Set(focus ? [focus.doc, ...refs.filter(touches).flatMap((r) => [r.from, r.to])] : [])
  const sectionsOf = (id: string) => byId.get(id)?.sections ?? []
  const rowY = (box: Box, id: string, sec: string) => {
    const i = sectionsOf(id).findIndex((s) => s.id === sec)
    return i < 0 ? box.y + card.head / 2 : box.y + card.head + (i + 0.5) * card.row
  }
  const shown = selected ? byId.get(selected) : undefined

  return (
    <div
      ref={canvas}
      onClick={() => setSelected(undefined)}
      onDoubleClick={(e) => !(e.target as Element).closest("[data-card], button") && fit(true)}
      onKeyDown={(e) => e.key === "Escape" && setSelected(undefined)}
      className={cn(
        "relative cursor-grab touch-none overflow-hidden bg-[radial-gradient(circle,var(--border)_1px,transparent_1px)] bg-[length:var(--dot,24px)_var(--dot,24px)] bg-[position:var(--x,0)_var(--y,0)] select-none active:cursor-grabbing",
        className,
      )}
    >
      {!layout && <Skeleton className="absolute inset-6 rounded-2xl" />}
      <div ref={stage} className={cn("absolute top-0 left-0 origin-top-left transition-opacity duration-300", !layout && "opacity-0")}>
        {layout && (
          <>
            {[...layout.groups].map(([name, b]) => (
              <div
                key={name}
                style={{ left: b.x, top: b.y, width: b.width, height: b.height, ["--tint" as never]: groupTint(groups, name) }}
                className={cn(
                  "absolute rounded-[22px] bg-[color-mix(in_srgb,var(--tint)_7%,var(--background))] ring-1 ring-[color-mix(in_srgb,var(--tint)_28%,transparent)] transition-[left,top,width,height,box-shadow] duration-300 ring-inset",
                  drag?.over === name && "ring-2 ring-(--tint)",
                )}
              >
                <span className="absolute top-3.5 left-5 text-[14px] font-semibold text-(--tint)">{name || "未分组"}</span>
              </div>
            ))}
            <Links layout={layout} focus={focus} detail={layout.detail} touches={touches} rowY={rowY} />
            {docs.map((d) => {
              const b = layout.cards.get(d.id)
              if (!b) return null
              const dragging = drag?.id === d.id
              return (
                <Card
                  key={d.id}
                  doc={d}
                  box={b}
                  detail={layout.detail}
                  busy={busy.has(d.id)}
                  selected={selected === d.id}
                  dim={!!focus && !related.has(d.id)}
                  offset={dragging ? drag : undefined}
                  onPointerDown={(e) => startDrag(e, d.id)}
                  onHover={(sec) => setHover({ doc: d.id, sec })}
                  onLeave={() => setHover(undefined)}
                  onSelect={() => (selected === d.id ? setSelected(undefined) : pick(d.id))}
                  onOpen={(sec) => open(d.id, sec)}
                />
              )
            })}
          </>
        )}
      </div>
      <div className="absolute top-3 left-3" onClick={(e) => e.stopPropagation()}>
        <Segmented
          value={detail}
          onChange={setDetail}
          items={[
            { value: "docs", label: "文档" },
            { value: "sections", label: "区块" },
          ]}
          className="material"
        />
      </div>
      <div className="material absolute bottom-3 left-3 flex items-center gap-0.5 rounded-[10px] p-0.5 shadow-raised" onClick={(e) => e.stopPropagation()}>
        <Button variant="ghost" size="icon-sm" aria-label="缩小" title="缩小" onClick={() => zoomBy(canvas.current!, behavior.current!, 0.8)}>
          <MinusIcon />
        </Button>
        <span className="w-10 text-center text-[12px] text-muted-foreground tabular-nums">{Math.round(scale * 100)}%</span>
        <Button variant="ghost" size="icon-sm" aria-label="放大" title="放大" onClick={() => zoomBy(canvas.current!, behavior.current!, 1.25)}>
          <PlusIcon />
        </Button>
        <Button variant="ghost" size="icon-sm" aria-label="适应画布" title="适应画布" onClick={() => fit(true)}>
          <ScanIcon />
        </Button>
      </div>
      <AnimatePresence>
        {shown && <Inspector key="inspector" doc={shown} docs={byId} refs={refs} onOpen={open} onSelect={pick} onClose={() => setSelected(undefined)} />}
      </AnimatePresence>
    </div>
  )
}

function zoomBy(el: HTMLDivElement, z: ZoomBehavior<HTMLDivElement, unknown>, factor: number) {
  z.scaleBy(select(el).transition().duration(180) as never, factor)
}

/** Links 画出引用: 文档明细下每两篇文档一条线, 突出时标出处数; 区块明细下每处引用一条线, 从区块到区块. */
function Links({
  layout,
  detail,
  focus,
  touches,
  rowY,
}: {
  layout: MapLayout
  detail: Detail
  focus?: Focus
  touches: (r: Ref) => boolean
  rowY: (box: Box, id: string, sec: string) => number
}) {
  const line = (on: boolean) =>
    cn("fill-none transition-[stroke,opacity] duration-150", on ? "stroke-primary" : "stroke-muted-foreground", focus && !on ? "opacity-15" : !on && "opacity-55")
  return (
    <svg width={layout.width} height={layout.height} className="pointer-events-none absolute top-0 left-0 overflow-visible">
      <defs>
        {["on", "off"].map((k) => (
          <marker key={k} id={`map-arrow-${k}`} viewBox="0 0 8 8" refX="7" refY="4" markerWidth="8" markerHeight="8" markerUnits="userSpaceOnUse" orient="auto-start-reverse">
            <path d="M0.5,0.5L7,4L0.5,7.5Z" className={k === "on" ? "fill-primary" : "fill-muted-foreground"} />
          </marker>
        ))}
      </defs>
      {detail === "docs"
        ? layout.links.map((l) => {
            const on = focus?.doc === l.a || focus?.doc === l.b
            const mark = `url(#map-arrow-${on ? "on" : "off"})`
            const mid = midpoint(l.points)
            const n = l.forward + l.backward
            return (
              <g key={l.id}>
                <path
                  d={roundedPath(l.points)}
                  strokeWidth={Math.min(1.25 + n * 0.25, 3)}
                  markerEnd={l.forward > 0 ? mark : undefined}
                  markerStart={l.backward > 0 ? mark : undefined}
                  className={line(on)}
                />
                {on && mid && (
                  <g transform={`translate(${mid.x},${mid.y})`}>
                    <rect x={-13} y={-9} width={26} height={18} rx={9} className="fill-primary" />
                    <text textAnchor="middle" dy="0.35em" className="fill-primary-foreground text-[11px] font-semibold tabular-nums">
                      {n}
                    </text>
                  </g>
                )}
              </g>
            )
          })
        : layout.refs.map((r, i) => {
            const from = layout.cards.get(r.from)
            const to = layout.cards.get(r.to)
            if (!from || !to) return null
            const on = touches(r)
            return (
              <path
                key={i}
                d={refCurve(from, rowY(from, r.from, r.fromSec), to, rowY(to, r.to, r.toSec))}
                strokeWidth={on ? 1.75 : 1}
                markerEnd={`url(#map-arrow-${on ? "on" : "off"})`}
                className={line(on)}
              />
            )
          })}
    </svg>
  )
}

/** Card 是一篇文档: 标题、核对进度与待核对数; 区块明细下逐行列出区块. 单击选中, 双击打开. */
function Card({
  doc: d,
  box: b,
  detail,
  busy,
  selected,
  dim,
  offset,
  onPointerDown,
  onHover,
  onLeave,
  onSelect,
  onOpen,
}: {
  doc: DocSummary
  box: Box
  detail: Detail
  busy: boolean
  selected: boolean
  dim: boolean
  offset?: { dx: number; dy: number }
  onPointerDown: (e: ReactPointerEvent) => void
  onHover: (sec?: string) => void
  onLeave: () => void
  onSelect: () => void
  onOpen: (sec?: string) => void
}) {
  const Icon = d.kind === DocKind.FLOW ? WorkflowIcon : FileTextIcon
  const review = reviewCount(d)
  return (
    <div
      data-card
      role="button"
      tabIndex={0}
      aria-pressed={selected}
      aria-label={d.title || d.id}
      style={{
        left: b.x,
        top: b.y,
        width: b.width,
        height: b.height,
        transform: offset && `translate(${offset.dx}px,${offset.dy}px)`,
      }}
      onPointerDown={onPointerDown}
      onMouseEnter={() => onHover()}
      onMouseLeave={onLeave}
      onFocus={() => onHover()}
      onBlur={onLeave}
      onClick={(e) => {
        e.stopPropagation()
        onSelect()
      }}
      onDoubleClick={() => onOpen()}
      onKeyDown={(e) => {
        if (e.key === "Enter") onOpen()
        if (e.key === " ") {
          e.preventDefault()
          onSelect()
        }
      }}
      className={cn(
        "absolute flex cursor-default flex-col rounded-2xl bg-card shadow-card outline-none transition-[left,top,height,opacity,box-shadow,transform] duration-300 ease-[cubic-bezier(0.3,0,0.1,1)] hover:shadow-raised focus-visible:ring-[3px] focus-visible:ring-ring/40",
        selected && "ring-2 ring-primary",
        dim && "opacity-30",
        offset && "z-20 cursor-grabbing shadow-raised transition-none",
      )}
    >
      <div className="flex h-[46px] shrink-0 items-center gap-2 px-3.5">
        <Icon className="size-4 shrink-0 text-primary" />
        <span className="min-w-0 truncate text-[14px] font-semibold">{d.title || d.id}</span>
        {busy && <span title="有会话正在改这篇文档" className="size-2 shrink-0 rounded-full bg-confirmed" />}
        {review > 0 && <span className="ml-auto shrink-0 text-[12px] font-semibold text-pending tabular-nums">{review}</span>}
      </div>
      {detail === "docs" ? (
        <SectionStrip sections={d.sections} className="mx-3.5" />
      ) : (
        d.sections.map((s) => {
          const state = sectionState(s)
          return (
            <div
              key={s.id}
              title={stateNames[state]}
              onMouseEnter={() => onHover(s.id)}
              onMouseLeave={() => onHover()}
              onDoubleClick={(e) => {
                e.stopPropagation()
                onOpen(s.id)
              }}
              style={{ height: card.row }}
              className="mx-1.5 flex shrink-0 items-center gap-2 rounded-lg px-2 text-[12.5px] hover:bg-fill"
            >
              <span className={cn("size-2 shrink-0 rounded-full", stateFill[state])} />
              <span className="min-w-0 truncate">{s.title}</span>
            </div>
          )
        })
      )}
    </div>
  )
}

/** Inspector 列出选中文档的区块与每一处引用, 窄画布下从底部显示. */
function Inspector({
  doc: d,
  docs,
  refs,
  onOpen,
  onSelect,
  onClose,
}: {
  doc: DocSummary
  docs: Map<string, DocSummary>
  refs: Ref[]
  onOpen: (id: string, sec?: string) => void
  onSelect: (id: string) => void
  onClose: () => void
}) {
  const review = reviewCount(d)
  const title = (id: string, sec: string) => docs.get(id)?.sections.find((s) => s.id === sec)?.title
  const list = (label: string, items: { id: string; sec: string; via: string }[]) =>
    items.length > 0 && (
      <section className="flex flex-col gap-px">
        <h3 className="px-2 pb-1 text-[12px] font-semibold text-muted-foreground">
          {label} {items.length}
        </h3>
        {items.map((r, i) => (
          <button key={i} type="button" onClick={() => onSelect(r.id)} onDoubleClick={() => onOpen(r.id, r.sec || undefined)} className={inspectorRow}>
            <span className="min-w-0 truncate">{docs.get(r.id)?.title || r.id}</span>
            {r.sec && <span className="min-w-0 shrink-[2] truncate text-muted-foreground">{title(r.id, r.sec) ?? r.sec}</span>}
            {r.via && <span className="ml-auto shrink-0 truncate pl-2 text-[12px] text-tertiary">{title(d.id, r.via)}</span>}
          </button>
        ))}
      </section>
    )
  return (
    <motion.aside
      {...fade}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onMouseDown={(e) => e.stopPropagation()}
      onWheel={(e) => e.stopPropagation()}
      className="absolute inset-x-3 bottom-14 flex max-h-[55%] cursor-default flex-col overflow-hidden rounded-2xl bg-popover/85 shadow-raised backdrop-blur-xl backdrop-saturate-200 min-[720px]:inset-x-auto min-[720px]:top-3 min-[720px]:right-3 min-[720px]:bottom-3 min-[720px]:max-h-none min-[720px]:w-80"
    >
      <header className="flex items-start gap-2 px-4 pt-3.5 pb-2.5">
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[15px] font-semibold">{d.title || d.id}</h2>
          <p className="truncate font-mono text-[12px] text-muted-foreground">{d.path}</p>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="关闭" className="-mt-0.5 -mr-1.5" onClick={onClose}>
          <XIcon />
        </Button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto overscroll-contain px-2 pb-3">
        <section className="flex flex-col gap-px">
          {d.sections.map((s) => {
            const state = sectionState(s)
            return (
              <button key={s.id} type="button" onClick={() => onOpen(d.id, s.id)} className={inspectorRow}>
                <span className={cn("size-2 shrink-0 rounded-full", stateFill[state])} />
                <span className="min-w-0 truncate">{s.title}</span>
                {state !== "confirmed" && <span className="ml-auto shrink-0 text-[12px] text-pending">{state === "partial" ? `${s.pointCount} 条` : "待核对"}</span>}
              </button>
            )
          })}
        </section>
        {list("引用", refs.filter((r) => r.from === d.id).map((r) => ({ id: r.to, sec: r.toSec, via: r.fromSec })))}
        {list("被引用", refs.filter((r) => r.to === d.id).map((r) => ({ id: r.from, sec: r.fromSec, via: r.toSec })))}
      </div>
      <footer className="hairline-t flex items-center gap-2 px-4 py-2.5">
        {review > 0 && <Capsule tone="pending">{review} 处待核对</Capsule>}
        <Button size="sm" className="ml-auto" onClick={() => onOpen(d.id)}>
          打开
        </Button>
      </footer>
    </motion.aside>
  )
}

const inspectorRow =
  "flex h-7 w-full shrink-0 cursor-default items-center gap-2 rounded-md px-2 text-left text-[13px] outline-none hover:bg-fill focus-visible:bg-fill"
