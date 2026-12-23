import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { motion } from "motion/react"
import { MessageSquarePlusIcon, PencilIcon, RotateCcwIcon } from "lucide-react"
import { cn } from "cn"

import { NotePopover } from "@/components/note"
import type { NoteAt } from "@/lib/notes"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { Block } from "@/gen/pair/v1/pair_pb"
import { useDocCtx } from "@/lib/nav"
import { useEditSketch } from "@/lib/queries"
import { sketchDoc, usePreset, useLink, type SketchMessage, type SketchMode, type SketchTool } from "@/lib/sketch"
import { useDark } from "@/lib/theme"

/**
 * SketchFrame 是每张草图外面的统一部件: 标题、各状态的切换与「并排」、重置, 以及出错与冲突时的提示.
 * 「写意见」让草图进入点选模式, 点选的元素带着编号写意见; 「编辑」让草图进入编辑模式, 改写的文字直接写回草图文件.
 */
export function SketchFrame({ block }: { block: Block }) {
  const doc = useDocCtx()
  const sketch = doc?.sketches.find((s) => block.sketch !== "" && s.path === block.sketch)
  const preset = usePreset()
  const dark = useDark()
  const link = useLink()
  const ref = useRef<HTMLIFrameElement>(null)
  const [mode, setMode] = useState<SketchMode>("try")
  const [run, setRun] = useState(0)
  // 文档首次渲染时同一批创建的 iframe 有时得不到布局 (内部高度始终为 0), 下一帧再创建.
  const [mounted, setMounted] = useState(false)
  useEffect(() => {
    const id = requestAnimationFrame(() => setMounted(true))
    return () => cancelAnimationFrame(id)
  }, [])
  const [states, setStates] = useState<string[]>([])
  const [state, setState] = useState("")
  // 首次得到高度时直接显示, 之后切换状态时高度平滑过渡.
  const [size, setSize] = useState({ height: 0, ease: false })
  // 出错记下所属的文档, 换了文档后自然失效.
  const [error, setError] = useState<{ doc: string; message: string } | null>(null)
  const [tool, setTool] = useState<SketchTool>("")
  const [note, setNote] = useState<NoteAt | null>(null)
  const editSketch = useEditSketch()
  // kept 是改写文字时所在的状态: 草图文件改动后文档重新加载, 从这个状态开始, 开发者不必重新点到这里.
  const kept = useRef("")

  const source = sketch?.exists && !sketch.conflictMarkers ? sketch.content : ""
  // 每份文档有自己的 token: 重置、换外观、换看法或草图改动后, 旧文档发来的消息 (包括卸载时的 leave) 都被丢弃.
  const id = useId()
  const token = `${id}.${run}.${digest(source)}.${mode}.${dark ? 1 : 0}`
  // 文档在依赖变化后重新组装; kept 不在依赖中, 只在草图改动、文档重新组装时生效.
  const [srcDoc, setSrcDoc] = useState("")
  useEffect(() => {
    setSrcDoc(source && preset.data ? sketchDoc(source, preset.data, mode, dark, token, kept.current) : "")
  }, [source, preset.data, mode, dark, token])
  const target = sketch ? (sketch.key ? `${doc!.id}#${sketch.key}` : doc!.id) : ""

  const live = useRef({ link, srcDoc, token, tool, state, target, editSketch })
  useEffect(() => {
    live.current = { link, srcDoc, token, tool, state, target, editSketch }
  })

  useEffect(() => {
    const onMessage = (e: MessageEvent<SketchMessage>) => {
      const m = e.data
      if (m?.pair !== "sketch" || m.token !== live.current.token) return
      // 卸载中的文档发来的消息没有来源窗口, 只凭 token 认定.
      if (e.source !== ref.current?.contentWindow && !(m.type === "leave" && e.source === null)) return
      switch (m.type) {
        case "ready":
          setStates(m.states)
          // 新文档没有经过 mouseleave 就替换了旧文档, 旧文档报告的编号作废.
          if (live.current.link?.from === "sketch") live.current.link.set(null, "sketch")
          if (live.current.tool) ref.current?.contentWindow?.postMessage({ pair: "sketch", type: "tool", tool: live.current.tool }, "*")
          break
        case "state":
          setState(m.state)
          break
        case "size":
          setSize((s) => ({ height: m.height, ease: s.height > 0 }))
          break
        case "hover":
          live.current.link?.set(m.n, "sketch")
          break
        case "places":
          live.current.link?.setPlaces(m.places)
          break
        case "error":
          setError({ doc: live.current.srcDoc, message: m.message || "未知错误" })
          break
        // 外框没有替换文档, 文档却被卸载了: 草图把自己的 iframe 导航到了别处.
        case "leave":
          setError({ doc: live.current.srcDoc, message: "草图离开了自己的页面" })
          break
        case "pick":
          setTool("")
          setNote({ target: live.current.target, sketch: true, num: m.n ? Number(m.n) : 0 })
          break
        case "edit": {
          const { target, state, editSketch } = live.current
          kept.current = state
          editSketch.mutate(
            { target, index: m.index, oldText: m.old, text: m.text },
            // 写回失败时重新加载草图, 去掉没有写进文件的文字.
            { onError: () => setRun((r) => r + 1) },
          )
          break
        }
      }
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  }, [])

  // 写意见与编辑互斥, 进入或退出时告诉草图.
  useEffect(() => {
    ref.current?.contentWindow?.postMessage({ pair: "sketch", type: "tool", tool }, "*")
  }, [tool])

  // 规则悬停时高亮草图里同号的元素; 元素在别的状态中时, 草图临时切换过去.
  const ruleN = link?.from === "rule" ? link.n : null
  useEffect(() => {
    ref.current?.contentWindow?.postMessage({ pair: "sketch", type: "hl", n: ruleN }, "*")
  }, [ruleN])

  const failed = error !== null && error.doc === srcDoc ? error.message : ""
  // 切换状态: 正在并排看时, 回到单个状态并从所选状态开始.
  const show = (s: string) => {
    if (s === "") return setMode("side")
    if (mode === "side") {
      kept.current = s
      setMode("try")
    } else {
      ref.current?.contentWindow?.postMessage({ pair: "sketch", type: "set", state: s }, "*")
    }
  }

  const title = block.title || "草图"
  if (!sketch?.exists || sketch.conflictMarkers) {
    return (
      <div className="flex items-baseline gap-2 rounded-xl bg-fill px-3 py-2.5 text-[13px]">
        <span className="font-semibold">{title}</span>
        <span className="text-muted-foreground">{sketch?.conflictMarkers ? "草图有冲突" : "草图文件不存在"}</span>
      </div>
    )
  }

  return (
    <div className="group/figure relative rounded-xl bg-fill">
      <NotePopover
        at={note}
        label={note && (note.num ? `草图「${title}」中的 (${note.num})` : `草图「${title}」`)}
        onClose={() => setNote(null)}
      >
        <div className="flex min-h-10 flex-wrap items-center gap-x-3 pt-1 pr-1.5 pl-3 text-[13px]">
          <span className="min-w-0 truncate font-semibold">{title}</span>
          {states.length > 1 && !failed && (
            <div role="tablist" aria-label="状态" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5">
              {[...states, ""].map((s) => {
                const on = mode === "side" ? s === "" : s === state
                return (
                  <button
                    key={s}
                    type="button"
                    role="tab"
                    aria-selected={on}
                    onClick={() => show(s)}
                    className={cn(
                      "relative h-7 whitespace-nowrap text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:text-primary",
                      on && "text-foreground",
                    )}
                  >
                    {s || "并排"}
                    {on && (
                      <motion.span
                        layoutId={id}
                        transition={{ type: "spring", bounce: 0.15, duration: 0.35 }}
                        className="absolute inset-x-0 bottom-0 h-[2px] rounded-full bg-primary"
                      />
                    )}
                  </button>
                )
              })}
            </div>
          )}
          {/* 工具悬停在图上时浮在右上角的边缘, 不占标题栏的位置; 触屏没有悬停, 直接排在标题栏里. */}
          <div
            className={cn(
              "absolute -top-3.5 right-2.5 z-10 flex translate-y-1 items-center gap-0.5 rounded-[9px] bg-popover p-0.5 opacity-0 shadow-raised transition-[opacity,translate] duration-150 group-focus-within/figure:translate-y-0 group-focus-within/figure:opacity-100 group-hover/figure:translate-y-0 group-hover/figure:opacity-100",
              "[@media(hover:none)]:static [@media(hover:none)]:ml-auto [@media(hover:none)]:translate-y-0 [@media(hover:none)]:bg-transparent [@media(hover:none)]:opacity-100 [@media(hover:none)]:shadow-none",
              tool && "translate-y-0 opacity-100",
            )}
          >
            {!failed && (
              <>
                <ToolButton label="写意见" on={tool === "note"} onClick={() => setTool((t) => (t === "note" ? "" : "note"))}>
                  <MessageSquarePlusIcon className="size-3.5" />
                </ToolButton>
                {!sketch.unmerged && (
                  <ToolButton label={tool === "edit" ? "完成编辑" : "编辑文字"} on={tool === "edit"} onClick={() => setTool((t) => (t === "edit" ? "" : "edit"))}>
                    <PencilIcon className="size-3.5" />
                  </ToolButton>
                )}
              </>
            )}
            <ToolButton
              label="重置"
              onClick={() => {
                kept.current = ""
                setError(null)
                setRun((r) => r + 1)
              }}
            >
              <RotateCcwIcon className="size-3.5" />
            </ToolButton>
          </div>
        </div>
      </NotePopover>
      {sketch.unmerged && <p className="px-3 pb-1.5 text-[12px] text-muted-foreground">草图有未解决的合并冲突，当前显示的是 HEAD 的版本</p>}
      {failed ? (
        <div className="px-3 pt-2 pb-4 text-center text-[13px]">
          <p className="text-destructive">草图出错</p>
          <p className="mt-0.5 text-[12px] break-words text-muted-foreground">{failed}</p>
        </div>
      ) : (
        mounted &&
        srcDoc && (
          <iframe
            // 重置即重新挂载, 草图从头运行.
            key={run}
            ref={ref}
            title={title}
            sandbox="allow-scripts"
            srcDoc={srcDoc}
            className={cn("block w-full rounded-b-xl border-0", size.ease && "transition-[height] duration-200 ease-out")}
            // 高度为 0 的 iframe 会被浏览器暂停渲染, 收到高度之前先给 1px.
            style={{ height: size.height || 1 }}
            onMouseLeave={() => link?.from === "sketch" && link.set(null, "sketch")}
          />
        )
      )}
    </div>
  )
}

/** ToolButton 是外框标题栏上的图标按钮; on 为真时表示所在模式已打开. */
function ToolButton({ label, on, onClick, children }: { label: string; on?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          aria-label={label}
          aria-pressed={on}
          className={cn("size-7 text-muted-foreground", on && "bg-primary/12 text-primary hover:bg-primary/18 hover:text-primary")}
          onClick={onClick}
        >
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}

// digest 是草图原文的短摘要, 只用来区分同一位置前后两份不同的文档.
function digest(s: string): string {
  let h = 0
  for (let i = 0; i < s.length; i++) h = (Math.imul(h, 31) + s.charCodeAt(i)) | 0
  return (h >>> 0).toString(36)
}
