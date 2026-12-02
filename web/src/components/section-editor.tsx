import { useState } from "react"
import CodeMirror, { EditorView, Prec } from "@uiw/react-codemirror"
import { markdown } from "@codemirror/lang-markdown"
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language"
import { tags as t } from "@lezer/highlight"
import { AnimatePresence, motion } from "motion/react"
import { CopyIcon, PlusIcon, RotateCcwIcon, XIcon } from "lucide-react"
import { useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { Textarea } from "@/components/ui/textarea"
import { type Doc, type Section } from "@/gen/pair/v1/pair_pb"
import { keys, useEdit } from "@/lib/queries"
import { client, errorText, isConflict } from "@/lib/rpc"
import { useDark } from "@/lib/theme"

type Draft = { id: string; text: string }

/** source 是区块的可编辑原文: 带锚点的标题行加正文, 去掉末尾空行; 保存时由 input 补回末尾换行. */
function source(s: Section): string {
  return `## ${s.title} <!-- #${s.id} -->\n${s.markdown.trimEnd()}`
}

/** sameAssumptions 判断编辑后的假设列表 (忽略空行) 与原列表是否一致. */
function sameAssumptions(drafts: Draft[], original: Section): boolean {
  const list = drafts.filter((a) => a.text.trim() !== "")
  return (
    list.length === original.assumptions.length &&
    list.every((a, i) => a.id === original.assumptions[i].id && a.text.trim() === original.assumptions[i].text)
  )
}

/** input 按 Edit 的区块输入格式组装: 假设有改动或非空时以只含 assumptions 的 Frontmatter 开头, 整体替换假设列表. */
function input(text: string, drafts: Draft[], original: Section): string {
  text = `${text.trimEnd()}\n`
  const list = drafts.filter((a) => a.text.trim() !== "")
  if (list.length === 0 && sameAssumptions(drafts, original)) return text
  // JSON 字符串即 YAML 双引号标量, 任意文本都能原样表达.
  const items = list.map((a) => `\n  - id: ${a.id}\n    text: ${JSON.stringify(a.text.trim())}`).join("")
  return `---\nassumptions:${items || " []"}\n---\n${text}`
}

/** nextId 为新假设生成区块内唯一的 ID. */
function nextId(drafts: Draft[]): string {
  for (let n = drafts.length + 1; ; n++) {
    if (!drafts.some((a) => a.id === `a${n}`)) return `a${n}`
  }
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

/** SectionEditor 就地编辑区块的 Markdown 源码与假设列表, 以读取时的 base 保存; 冲突时保留编辑内容并提供重新载入. */
export function SectionEditor({ doc, section, onDone }: { doc: Doc; section: Section; onDone: () => void }) {
  const qc = useQueryClient()
  const edit = useEdit()
  const dark = useDark()
  const [base, setBase] = useState(doc.base)
  const [origin, setOrigin] = useState(section)
  const [text, setText] = useState(() => source(section))
  const [drafts, setDrafts] = useState<Draft[]>(() => section.assumptions.map((a) => ({ id: a.id, text: a.text })))
  const [error, setError] = useState<{ conflict: boolean; message: string } | null>(null)
  const target = `${doc.id}#${section.id}`
  const content = input(text, drafts, origin)
  const dirty = text !== source(origin) || !sameAssumptions(drafts, origin)

  const save = () => {
    if (edit.isPending) return
    if (!dirty) return onDone()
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
    const latest = (await client.getDoc({ id: doc.id, kind: doc.kind })).doc!
    qc.setQueryData(keys.doc(doc.kind, doc.id), latest)
    const s = latest.sections.find((x) => x.id === section.id)
    if (!s) {
      setError({ conflict: true, message: "该区块已被删除，无法载入最新内容。" })
      return
    }
    setBase(latest.base)
    setOrigin(s)
    setText(source(s))
    setDrafts(s.assumptions.map((a) => ({ id: a.id, text: a.text })))
    setError(null)
  }

  return (
    // ⌘S 与 ⌘↩ 在编辑器与假设输入框中都保存.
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

      <div className="flex flex-col gap-1.5">
        <div className="flex items-center justify-between">
          <span className="text-[13px] text-muted-foreground">假设</span>
          <Button
            variant="plain"
            size="sm"
            className="-mr-2.5"
            onClick={() => setDrafts((d) => [...d, { id: nextId(d), text: "" }])}
          >
            <PlusIcon />
            添加
          </Button>
        </div>
        <AnimatePresence initial={false}>
          {drafts.map((a, i) => (
            <motion.div
              key={a.id}
              initial={{ opacity: 0, height: 0 }}
              animate={{ opacity: 1, height: "auto" }}
              exit={{ opacity: 0, height: 0 }}
              className="overflow-hidden"
            >
              <div className="flex items-start gap-2 pb-2">
                <Textarea
                  value={a.text}
                  rows={1}
                  autoFocus={a.text === ""}
                  placeholder="输入假设内容…"
                  className="min-h-9 flex-1 py-2 text-[14px] leading-5"
                  onChange={(e) => setDrafts((d) => d.map((x, j) => (j === i ? { ...x, text: e.target.value } : x)))}
                />
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label="删除假设"
                  className="-mr-1.5 mt-1"
                  onClick={() => setDrafts((d) => d.filter((_, j) => j !== i))}
                >
                  <XIcon />
                </Button>
              </div>
            </motion.div>
          ))}
        </AnimatePresence>
        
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
