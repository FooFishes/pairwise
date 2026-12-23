import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { AnimatePresence, motion } from "motion/react"

import { LinkContext, useLink, type Link, type Place } from "@/lib/sketch"

/** PlateLink 提供一张草图与其规则之间的联动: 高亮的编号, 以及草图中各编号元素当前的位置. */
export function PlateLink({ children }: { children: ReactNode }) {
  const [hl, setHl] = useState<Pick<Link, "n" | "from">>({ n: null, from: "rule" })
  const [places, setPlaces] = useState<Place[]>([])
  const value = useMemo<Link>(() => ({ ...hl, places, setPlaces, set: (n, from) => setHl({ n, from }) }), [hl, places])
  return <LinkContext value={value}>{children}</LinkContext>
}

/**
 * Plate 把草图与带编号的规则并排: 草图在左, 滚动时停在视口内, 读到哪条规则都看得见图;
 * 高亮一条规则时, 引线从规则画到草图边缘, 停在它所指元素的高度, 不压住草图里的其他内容. 宽度不够时规则接在草图下方, 不画引线.
 */
export function Plate({ figure, rules }: { figure: ReactNode; rules: { n: string; node: ReactNode }[] }) {
  const { n, places } = useLink()!
  const root = useRef<HTMLDivElement>(null)
  const [line, setLine] = useState("")

  useLayoutEffect(() => {
    const el = root.current!
    const trace = () => {
      const place = places.find((p) => p.n === n)
      const rule = el.querySelector(`[data-rule="${n}"]`)?.getBoundingClientRect()
      const frame = el.querySelector("iframe")?.getBoundingClientRect()
      if (!place || !rule || !frame || rule.left < frame.right) return setLine("")
      const box = el.getBoundingClientRect()
      const x1 = frame.right - box.left
      const y1 = frame.top - box.top + place.y + place.h / 2
      const x2 = rule.left - box.left - 8
      const y2 = rule.top - box.top + 12
      const bend = (x2 - x1) / 2
      setLine(`M${x2},${y2}C${x2 - bend},${y2} ${x1 + bend},${y1} ${x1},${y1}`)
    }
    trace()
    if (n === null) return
    window.addEventListener("scroll", trace, { capture: true, passive: true })
    return () => window.removeEventListener("scroll", trace, { capture: true })
  }, [n, places])

  if (rules.length === 0) return figure
  return (
    <div ref={root} className="@container relative">
      <div className="flex flex-col gap-4 @[700px]:grid @[700px]:grid-cols-[minmax(0,1fr)_minmax(0,40%)] @[700px]:gap-x-8">
        <div className="min-w-0 @[700px]:sticky @[700px]:self-start @[700px]:top-16">{figure}</div>
        <div className="flex min-w-0 flex-col gap-3 @[700px]:pt-2">
          {rules.map(({ n, node }, i) => (
            <div key={i} data-rule={n}>
              {node}
            </div>
          ))}
        </div>
      </div>
      <svg className="pointer-events-none absolute inset-0 z-[1] size-full overflow-visible" aria-hidden>
        <AnimatePresence>
          {line && (
            <motion.path
              key={n}
              d={line}
              initial={{ pathLength: 0, opacity: 0 }}
              animate={{ pathLength: 1, opacity: 1 }}
              exit={{ opacity: 0, transition: { duration: 0.1 } }}
              transition={{ pathLength: { duration: 0.28, ease: [0.3, 0, 0.1, 1] }, opacity: { duration: 0.08 } }}
              className="fill-none stroke-primary"
              strokeWidth={1.5}
              strokeLinecap="round"
            />
          )}
        </AnimatePresence>
      </svg>
    </div>
  )
}
