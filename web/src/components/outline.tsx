import { useState, type MouseEvent } from "react"
import { ChevronRightIcon } from "lucide-react"
import { cn } from "cn"

import { BlockView, Markdown } from "@/components/blocks"
import { Button } from "@/components/ui/button"
import { BlockKind, PointOp, type Point } from "@/gen/pair/v1/pair_pb"
import { CodeEditContext } from "@/lib/choice"
import { useEditPoint } from "@/lib/queries"
import { hasPending } from "@/lib/ui"

type Shared = {
  // target 为空时只读: 不提供接受、移除与改值.
  target?: string
  // pendingOnly 只显示待核对条目及其上级.
  pendingOnly?: boolean
}

/** Outline 把区块正文画成大纲: 要点在上, 细则收在其下; 待核对条目可逐条接受或移除, 行内代码可就地改值. */
export function Outline({ points, className, ...shared }: Shared & { points: Point[]; className?: string }) {
  const visible = shared.pendingOnly ? points.filter(hasPending) : points
  return (
    <div className={cn("flex flex-col", className)}>
      {visible.map((p, i) => (
        // 按位置而非哈希取 key: 条目内容变化后保留展开状态. 相邻列表项的间距与列表行距一致, 其余按段落间距.
        <Node key={i} point={p} className={i > 0 ? (p.marker && visible[i - 1].marker ? "mt-3" : "mt-4") : undefined} {...shared} />
      ))}
    </div>
  )
}

function Node({ point: p, className, target, pendingOnly }: Shared & { point: Point; className?: string }) {
  const edit = useEditPoint()
  const has = p.children.length > 0
  const flagged = hasPending(p)
  // 标题、加粗或冒号引出的分组默认展开, 列表项的细则默认收起; 其下出现待核对条目时展开.
  const [open, setOpen] = useState(flagged || (has && p.marker === ""))
  const [seen, setSeen] = useState(flagged)
  if (flagged !== seen) {
    setSeen(flagged)
    if (flagged) setOpen(true)
  }
  const act = (op: PointOp) => target && edit.mutate({ target, point: p.hash, op })
  const toggle = (e: MouseEvent) => {
    // 链接、按钮、可改的值、图表平移与选中文字都不算折叠操作.
    if ((e.target as Element).closest("a, button, code, [role=radio], .mermaid-canvas") || !getSelection()?.isCollapsed) return
    setOpen((v) => !v)
  }
  return (
    <div
      className={cn(
        "relative",
        p.pending && "before:absolute before:inset-y-0 before:-left-2.5 before:w-0.5 before:rounded-full before:bg-pending",
        className,
      )}
    >
      <div className="group/head relative flex items-baseline gap-1.5" onClick={has ? toggle : undefined}>
        {has ? (
          <button
            type="button"
            aria-expanded={open}
            aria-label={open ? "收起" : "展开"}
            className="-mx-0.5 flex w-4 shrink-0 justify-center rounded-[5px] text-[15px] text-tertiary outline-none hover:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
            onClick={() => setOpen((v) => !v)}
          >
            {/* 零宽字符提供基线, 图标与首行文字对齐. */}
            &#8203;
            <ChevronRightIcon className={cn("size-3.5 self-center transition-transform duration-200", open && "rotate-90")} strokeWidth={2.4} />
          </button>
        ) : (
          p.marker && <span className="w-3 shrink-0 text-center text-[15px] whitespace-nowrap text-tertiary tabular-nums">{p.marker}</span>
        )}
        <div className="min-w-0 flex-1">
          {p.block?.kind === BlockKind.MARKDOWN ? (
            <CodeEditContext
              value={
                target
                  ? (index, oldValue, value) => edit.mutateAsync({ target, point: p.hash, op: PointOp.SET_VALUE, index, oldValue, value })
                  : null
              }
            >
              <Markdown text={p.block.markdown} />
            </CodeEditContext>
          ) : (
            p.block && <BlockView block={p.block} />
          )}
        </div>
        {has && !open && <span className="shrink-0 text-[12px] text-muted-foreground tabular-nums">{p.children.length}</span>}
        {p.pending && target && (
          // 悬停时浮在行尾, 不占正文宽度; 触屏设备没有悬停, 始终显示并排在行内.
          <div className="absolute top-0 right-0 flex gap-1 bg-card pl-2 opacity-0 shadow-[-10px_0_8px_var(--card)] transition-opacity duration-150 group-focus-within/head:opacity-100 group-hover/head:opacity-100 [@media(hover:none)]:static [@media(hover:none)]:shrink-0 [@media(hover:none)]:self-start [@media(hover:none)]:opacity-100 [@media(hover:none)]:shadow-none">
            <Button variant="gray" size="sm" className="-my-1 h-6 px-2 text-[12px]" disabled={edit.isPending} onClick={() => act(PointOp.REMOVE)}>
              移除
            </Button>
            <Button variant="tinted" size="sm" className="-my-1 h-6 px-2 text-[12px]" disabled={edit.isPending} onClick={() => act(PointOp.ACCEPT)}>
              接受
            </Button>
          </div>
        )}
      </div>
      {has && (
        <div className={cn("grid transition-[grid-template-rows] duration-200", open ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
          {/* 收起时裁掉内容; 左右留出余量, 不裁掉待核对条目的色条. */}
          <div className={cn("-mx-3 min-h-0 px-3", !open && "invisible overflow-hidden")} inert={!open}>
            {/* 待核对条目整体待核对, 其下不再逐条筛选. */}
            <Outline points={p.children} target={target} pendingOnly={pendingOnly && !p.pending} className="pt-3 pl-5" />
          </div>
        </div>
      )}
    </div>
  )
}
