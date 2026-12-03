import { useState } from "react"
import CodeMirror, { EditorView, Prec } from "@uiw/react-codemirror"
import { markdown } from "@codemirror/lang-markdown"
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language"
import { tags as t } from "@lezer/highlight"
import { AnimatePresence, motion } from "motion/react"
import { CopyIcon, RotateCcwIcon } from "lucide-react"
import { useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { type Doc, type Section } from "@/gen/pair/v1/pair_pb"
import { keys, useEdit, useProject } from "@/lib/queries"
import { client, errorText, isConflict } from "@/lib/rpc"
import { useDark } from "@/lib/theme"

/** source 是区块的可编辑原文: 带锚点的标题行加正文, 去掉末尾空行. */
function source(s: Section): string {
  return `## ${s.title} <!-- #${s.id} -->\n${s.markdown.trimEnd()}`
}

// 克制的语法高亮: 标题与强调只加粗, 注释与引用用次要文字色, 链接用强调色, 不加下划线与彩色.
const highlight = HighlightStyle.define([
  { tag: [t.heading, t.strong], fontWeight: "600" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: [t.comment, t.processingInstruction, t.meta, t.quote, t.contentSeparator], color: "var(--muted-foreground)" },
  { tag: [t.link, t.url], color: "var(--primary)" },
  { tag: t.monospace, color: "var(--foreground)" },
])

const extensions = [markdown(), EditorView.lineWrapping, syntaxHighlighting(highlight)]

// 覆盖内置明暗主题的背景与字体, 与界面一致.
const editorTheme = Prec.highest(EditorView.theme({
  "&": { fontSize: "13px", backgroundColor: "transparent" },
  "&.cm-focused": { outline: "none" },
  ".cm-content": { fontFamily: "var(--font-mono)", padding: "12px 0", caretColor: "var(--primary)" },
  ".cm-line": { padding: "0 14px", lineHeight: "1.65" },
  ".cm-gutters": { display: "none" },
  ".cm-scroller": { overflow: "auto", maxHeight: "60vh" },
}))

/** SectionEditor 就地编辑区块的 Markdown 源码, 以读取时的 base 保存; 冲突时保留编辑内容并提供重新载入. */
export function SectionEditor({ doc, section, onDone }: { doc: Doc; section: Section; onDone: () => void }) {
  const qc = useQueryClient()
  const project = useProject()
  const edit = useEdit()
  const dark = useDark()
  const [base, setBase] = useState(doc.base)
  const [text, setText] = useState(() => source(section))
  const [error, setError] = useState<{ conflict: boolean; message: string } | null>(null)
  const target = `${doc.id}#${section.id}`
  // 末尾补回换行.
  const content = `${text.trimEnd()}\n`

  // 未改动也调用 Edit: 「保存并确认」始终确认目标区块.
  const save = () => {
    if (edit.isPending) return
    setError(null)
    edit.mutate(
      { target, content, base },
      {
        onSuccess: () => {
          toast.success("已保存并确认")
          onDone()
        },
        onError: (err) =>
          setError(
            isConflict(err)
              ? { conflict: true, message: "该区块在编辑期间已被修改。请先复制当前内容，载入最新版本后再合并改动。" }
              : { conflict: false, message: errorText(err).split("\n")[0] },
          ),
      },
    )
  }

  // 重新载入最新内容覆盖编辑器, 只在开发者明确点击后执行.
  const reload = async () => {
    const latest = (await client.getDoc({ project, id: doc.id, kind: doc.kind })).doc!
    qc.setQueryData(keys.doc(project, doc.kind, doc.id), latest)
    const s = latest.sections.find((x) => x.id === section.id)
    if (!s) {
      setError({ conflict: true, message: "该区块已被删除，无法载入最新内容。" })
      return
    }
    setBase(latest.base)
    setText(source(s))
    setError(null)
  }

  return (
    // ⌘S 与 ⌘↩ 保存.
    <div
      className="flex flex-col gap-3"
      onKeyDownCapture={(e) => {
        if ((e.metaKey || e.ctrlKey) && (e.key === "s" || e.key === "Enter")) {
          e.preventDefault()
          e.stopPropagation()
          save()
        }
      }}
    >
      <div className="overflow-hidden rounded-xl bg-fill transition-shadow duration-150 focus-within:ring-[3px] focus-within:ring-ring/30">
        <CodeMirror
          value={text}
          onChange={setText}
          theme={dark ? "dark" : "light"}
          extensions={[...extensions, editorTheme]}
          autoFocus
          basicSetup={{
            lineNumbers: false,
            foldGutter: false,
            highlightActiveLine: false,
            highlightActiveLineGutter: false,
            syntaxHighlighting: false,
          }}
        />
      </div>

      <AnimatePresence initial={false}>
        {error && (
          <motion.div
            initial={{ opacity: 0, y: -4 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            role="alert"
            className="flex flex-col gap-1.5 rounded-xl bg-destructive/[0.08] p-3.5"
          >
            <p className="text-[14px] font-semibold text-destructive">
              {error.conflict ? "内容存在冲突" : "保存失败"}
            </p>
            <p className="text-[13px] text-foreground/80">{error.message}</p>
            {error.conflict && (
              <div className="mt-1 flex flex-wrap gap-1.5">
                <Button
                  variant="gray"
                  size="sm"
                  onClick={() => {
                    void navigator.clipboard.writeText(content)
                    toast.success("已复制当前内容")
                  }}
                >
                  <CopyIcon />
                  复制当前内容
                </Button>
                <Button variant="default" size="sm" onClick={() => void reload()}>
                  <RotateCcwIcon />
                  载入最新版本
                </Button>
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>

      <div className="flex items-center justify-end gap-1.5">
        <Kbd className="mr-auto hidden sm:inline-flex">⌘S</Kbd>
        <Button variant="gray" onClick={onDone}>
          取消
        </Button>
        <Button disabled={edit.isPending} onClick={save}>
          保存并确认
        </Button>
      </div>
    </div>
  )
}
