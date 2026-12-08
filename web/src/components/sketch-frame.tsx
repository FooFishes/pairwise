import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { MessageSquarePlusIcon, PencilIcon, RotateCcwIcon } from "lucide-react"
import { cn } from "cn"

import { Segmented } from "@/components/kit"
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
 * SketchFrame 是每张草图外面的统一部件: 标题、当前状态、动手试与并排看、重置, 以及出错与冲突时的提示.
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
  const [height, setHeight] = useState(0)
  // 出错与编号的可见性都记下所属的文档或编号, 换了文档或编号后自然失效.
  const [error, setError] = useState<{ doc: string; message: string } | null>(null)
  const [reply, setReply] = useState<{ n: string; visible: boolean } | null>(null)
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
          setHeight(m.height)
          break
        case "hover":
          live.current.link?.set(m.n, "sketch")
          break
        case "hl":
          setReply({ n: m.n, visible: m.visible })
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

  // 规则悬停时高亮草图里同号的元素.
  const ruleN = link?.from === "rule" ? link.n : null
  useEffect(() => {
    ref.current?.contentWindow?.postMessage({ pair: "sketch", type: "hl", n: ruleN }, "*")
  }, [ruleN])

  const failed = error !== null && error.doc === srcDoc ? error.message : ""
  const hidden = ruleN !== null && reply?.n === ruleN && !reply.visible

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
    <div className="overflow-hidden rounded-xl bg-fill">
      <NotePopover
        at={note}
        label={note && (note.num ? `草图「${title}」中的 (${note.num})` : `草图「${title}」`)}
        onClose={() => setNote(null)}
      >
        <div className="flex min-h-10 flex-wrap items-center gap-x-2 gap-y-1 py-1.5 pr-1.5 pl-3 text-[13px]">
          <span className="min-w-0 truncate font-semibold">{title}</span>
          {states.length > 0 && mode === "try" && !failed && state && (
            <span className="shrink-0 rounded-full bg-card px-2 text-[12px] leading-5 whitespace-nowrap">{state}</span>
          )}
          {/* 提示放在标题栏里: 放在草图上方会推动下面的规则, 鼠标随之离开规则, 提示又消失. */}
          {hidden && mode === "try" && states.length > 0 && (
            <span className="min-w-0 truncate text-[12px] text-muted-foreground">
              ({ruleN}) 不在当前状态。
              <button type="button" className="text-primary" onClick={() => setMode("side")}>
                并排看
              </button>
            </span>
          )}
          {/* 控件成组靠右; 窄屏放不下时整组换到下一行, 标题不被挤短. */}
          <div className="ml-auto flex items-center gap-2">
            {states.length > 0 && !failed && (
              <Segmented
                value={mode}
                onChange={setMode}
                className="h-7 [&_button]:min-w-0 [&_button]:px-2 [&_button]:text-[12px]"
                items={[
                  { value: "try", label: "动手试" },
                  { value: "side", label: "并排看" },
                ]}
              />
            )}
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
            className="block w-full border-0"
            // 高度为 0 的 iframe 会被浏览器暂停渲染, 收到高度之前先给 1px.
            style={{ height: height || 1 }}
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
