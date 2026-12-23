import { cn } from "cn"

import type { SectionSummary } from "@/gen/pair/v1/pair_pb"
import { sectionState, stateFill, stateNames } from "@/lib/graph"

/** SectionStrip 按文档中的顺序把每个区块画成一格, 已确认的填满. 给出 onOpen 时每一格可以点击, 打开对应的区块. */
export function SectionStrip({
  sections,
  onOpen,
  className,
}: {
  sections: SectionSummary[]
  onOpen?: (id: string) => void
  className?: string
}) {
  const done = sections.filter((s) => sectionState(s) === "confirmed").length
  return (
    <span role="img" aria-label={`${sections.length} 个区块，${done} 个已确认`} className={cn("flex h-1.5 gap-[3px]", className)}>
      {sections.map((s) => {
        const state = sectionState(s)
        return (
          <span
            key={s.id}
            title={`${s.title} · ${stateNames[state]}`}
            onClick={
              onOpen &&
              ((e) => {
                e.stopPropagation()
                onOpen(s.id)
              })
            }
            className={cn(
              "relative h-full min-w-[4px] flex-1 rounded-full transition-[scale,background-color] duration-200 hover:scale-y-175",
              // 色条只有几像素高, 点击范围向上下扩大.
              onOpen && "after:absolute after:-inset-y-2.5 after:inset-x-0",
              stateFill[state],
            )}
          />
        )
      })}
    </span>
  )
}
