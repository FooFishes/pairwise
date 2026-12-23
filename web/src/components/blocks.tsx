import { useContext, useState, type ComponentProps } from "react"
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown"
import remarkGfm from "remark-gfm"
import { AnimatePresence, motion } from "motion/react"
import { CheckIcon, HourglassIcon } from "lucide-react"
import { cn } from "cn"

import { Mermaid } from "@/components/mermaid"
import { SketchFrame } from "@/components/sketch-frame"
import { Capsule, Segmented, Title } from "@/components/kit"
import { BlockKind, type Block, type BlockItem } from "@/gen/pair/v1/pair_pb"
import { ChoiceContext, ValueEditContext, type Choice } from "@/lib/choice"
import { routeHash, useNav } from "@/lib/nav"
import { splitTarget } from "@/lib/rpc"
import { fade, plainTitle } from "@/lib/ui"

type MdNode = { type: string; value?: string; url?: string; children?: MdNode[] }

// 与 internal/doc 的 refRe 一致: @doc、@doc#sec 与 @doc#sec/sub; 前一个字符是字母数字时不算引用 (如邮箱).
const refRe = /(?<![A-Za-z0-9])@[A-Za-z0-9_-]+(?:#[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)?)?/g

/** splitRefs 把文本节点中的引用切成以引用原文为地址的链接节点. */
function splitRefs(node: MdNode): MdNode[] {
  const text = node.value!
  const out: MdNode[] = []
  let last = 0
  for (const m of text.matchAll(refRe)) {
    if (m.index > last) out.push({ type: "text", value: text.slice(last, m.index) })
    out.push({ type: "link", url: m[0], children: [{ type: "text", value: m[0] }] })
    last = m.index + m[0].length
  }
  if (last === 0) return [node]
  if (last < text.length) out.push({ type: "text", value: text.slice(last) })
  return out
}

/** remarkRefs 把正文中的引用转为链接; 只处理文本节点, 代码与已有链接内的引用保持原样. */
function remarkRefs() {
  const walk = (node: MdNode) => {
    if (node.type === "link" || node.type === "linkReference" || !node.children) return
    node.children = node.children.flatMap((c) => {
      if (c.type === "text") return splitRefs(c)
      walk(c)
      return [c]
    })
  }
  return walk
}

/** MdLink 渲染正文链接: 引用解析到文档时显示所指文档或区块的标题, 点击时跳转并定位; 解析不到时按原文显示. */
function MdLink({ node, href = "", children, ...props }: ComponentProps<"a"> & ExtraProps) {
  const { resolve, go, docs } = useNav()
  if (!href.startsWith("@")) {
    return (
      <a href={href} target="_blank" rel="noreferrer" {...props}>
        {children}
      </a>
    )
  }
  const route = resolve(href)
  if (!route) return <span className="ref ref-missing">{children}</span>
  const [id, sec] = splitTarget(href.slice(1))
  const doc = docs.find((d) => d.id === id)
  const section = doc?.sections.find((s) => s.id === sec.split("/")[0])
  return (
    <a
      href={routeHash(route)}
      className="ref"
      title={href}
      onClick={(e) => {
        // 经 go 跳转才会递增 seq, 重复点击同一引用也会再次定位.
        e.preventDefault()
        go(route)
      }}
    >
      {plainTitle(section?.title || doc?.title || "") || children}
    </a>
  )
}

// 与 internal/doc 的 valueRe 一致: 花括号内不含花括号与换行; 空的、以 # 开头或含 = 的是属性, 不是可改的值.
const valueRe = /\{([^{}\n]*)\}/g

type MdText = MdNode & { position?: { start: { offset?: number }; end: { offset?: number } } }
type MdValue = MdNode & { data: { hName: string; hProperties: Record<string, unknown> } }

/** remarkValues 按出现顺序给可改的值 {…} 编号, 与 internal/doc 中条目的值序号一致; 标题行末尾的属性去掉不显示. */
function remarkValues() {
  return (tree: MdNode, file: { value: unknown }) => {
    const src = String(file.value)
    let n = 0
    const split = (node: MdText): MdNode[] => {
      const text = node.value!
      // 文本节点中含 \{ 转义时, 原文比节点文字长; 转义的花括号不算值.
      const raw = src.slice(node.position?.start.offset ?? 0, node.position?.end.offset ?? 0)
      const out: MdNode[] = []
      let last = 0
      for (const m of text.matchAll(valueRe)) {
        const inner = m[1].trim()
        if (inner === "" || inner.startsWith("#") || inner.includes("=") || raw.includes("\\" + m[0])) continue
        if (m.index > last) out.push({ type: "text", value: text.slice(last, m.index) })
        const v: MdValue = { type: "value", children: [{ type: "text", value: m[1] }], data: { hName: "var", hProperties: { "data-vi": n++ } } }
        out.push(v)
        last = m.index + m[0].length
      }
      if (last === 0) return [node]
      if (last < text.length) out.push({ type: "text", value: text.slice(last) })
      return out
    }
    const walk = (node: MdNode) => {
      if (!node.children) return
      if (node.type === "heading") {
        // 标题行末尾的 {#id} 是锚点, 不是正文.
        const tail = node.children.at(-1)
        if (tail?.type === "text") tail.value = tail.value!.replace(/\s*\{[^{}\n]*\}\s*$/, "")
        return
      }
      node.children = node.children.flatMap((c) => {
        if (c.type === "text") return split(c)
        walk(c)
        return [c]
      })
    }
    walk(tree)
  }
}

/** MdValue 渲染可改的值: 可改值时点击即编辑, 回车或失焦提交, Esc 放弃. */
function MdValue({ node, children, ...props }: ComponentProps<"var"> & ExtraProps & { "data-vi"?: number }) {
  const edit = useContext(ValueEditContext)
  const index = props["data-vi"]
  const value = String(children)
  if (!edit || index === undefined) return <var>{value}</var>
  return (
    <var
      contentEditable="plaintext-only"
      suppressContentEditableWarning
      spellCheck={false}
      className="cursor-text outline-none transition-[background-color,box-shadow] duration-150 hover:bg-muted focus:bg-card focus:ring-[1.5px] focus:ring-primary"
      onFocus={(e) => getSelection()?.selectAllChildren(e.currentTarget)}
      onKeyDown={(e) => {
        if (e.key === "Escape") e.currentTarget.textContent = value
        if (e.key === "Escape" || e.key === "Enter") {
          e.preventDefault()
          e.currentTarget.blur()
        }
      }}
      onBlur={(e) => {
        const el = e.currentTarget
        const next = (el.textContent ?? "").trim()
        // 先还原为旧值: 提交成功后由新文档重新渲染, 失败时保持旧值.
        el.textContent = value
        if (next !== "" && next !== value) void edit(index, value, next).catch(() => {})
      }}
    >
      {value}
    </var>
  )
}

const remarkPlugins = [remarkGfm, remarkRefs, remarkValues]
const components: Components = { a: MdLink, var: MdValue }

/** Markdown 渲染普通正文; 跳过 HTML, 标题的锚点不显示. */
export function Markdown({ text, className }: { text: string; className?: string }) {
  return (
    <div className={cn("md", className)}>
      <ReactMarkdown remarkPlugins={remarkPlugins} components={components} skipHtml>
        {text}
      </ReactMarkdown>
    </div>
  )
}

export function Blocks({ blocks, className }: { blocks: Block[]; className?: string }) {
  return (
    <div className={cn("flex flex-col gap-3", className)}>
      {blocks.map((b, i) => (
        <BlockView key={b.id || i} block={b} />
      ))}
    </div>
  )
}

export function BlockView({ block }: { block: Block }) {
  switch (block.kind) {
    case BlockKind.MERMAID:
      // 工作台只渲染时序图, 其他 Mermaid 图按代码块显示.
      return block.code.trimStart().startsWith("sequenceDiagram") ? <Mermaid code={block.code} /> : <Markdown text={block.markdown} />
    case BlockKind.COMPARE:
      return <Compare block={block} />
    case BlockKind.SCENARIOS:
      return <Scenarios block={block} />
    case BlockKind.WORKAROUND:
      return <Workaround block={block} />
    case BlockKind.SKETCH:
      return <SketchFrame block={block} />
    default:
      return <Markdown text={block.markdown} />
  }
}

/** Compare 展示方案对比: 窄屏纵向堆叠, 宽屏并排. 决策卡片中的方案对比可直接点选. */
function Compare({ block }: { block: Block }) {
  const choice = useContext(ChoiceContext)
  const choosable = !!choice && block.items.every((i) => choice.options.some((o) => o.id === i.id))
  return (
    <div
      role={choosable ? (choice.multiple ? "group" : "radiogroup") : undefined}
      data-choices={choosable || undefined}
      className="grid gap-2.5 transition-opacity duration-200 md:grid-cols-[repeat(auto-fit,minmax(15rem,1fr))]"
    >
      {block.items.map((item) =>
        choosable ? (
          <Option key={item.id} item={item} choice={choice} />
        ) : (
          <div key={item.id} className="flex flex-col gap-2.5 rounded-xl p-3.5 ring-1 ring-border ring-inset">
            <div className="trim text-[15px] leading-6 font-semibold">
              <Title text={item.title} />
            </div>
            <Blocks blocks={item.blocks} />
          </div>
        ),
      )}
    </div>
  )
}

function Option({ item, choice }: { item: BlockItem; choice: Choice }) {
  const picked = choice.picked.includes(item.id)
  const pick = choice.onPick
  return (
    <div
      role={choice.multiple ? "checkbox" : "radio"}
      aria-checked={picked}
      tabIndex={pick ? 0 : -1}
      onClick={(e) => {
        // 图表平移与正文链接不算选择.
        if ((e.target as Element).closest(".mermaid-canvas, a")) return
        pick?.(item.id)
      }}
      onKeyDown={(e) => {
        if ((e.key === " " || e.key === "Enter") && !e.metaKey && !e.ctrlKey) {
          e.preventDefault()
          pick?.(item.id)
        }
      }}
      className={cn(
        "flex flex-col gap-2 rounded-xl bg-card p-3.5 text-left ring-1 ring-border outline-none ring-inset transition-[box-shadow,background-color] duration-200",
        pick && "cursor-pointer hover:bg-fill focus-visible:ring-[3px] focus-visible:ring-ring/40",
        picked && "bg-primary/[0.06] ring-2 ring-primary hover:bg-primary/[0.06]",
      )}
    >
      <div className="flex min-h-[22px] items-center gap-2.5">
        <span
          className={cn(
            "flex size-[22px] shrink-0 items-center justify-center transition-[background-color,box-shadow] duration-200",
            choice.multiple ? "rounded-[6px]" : "rounded-full",
            picked ? "bg-primary text-primary-foreground" : "ring-[1.5px] ring-tertiary ring-inset",
          )}
        >
          <AnimatePresence initial={false}>
            {picked && (
              <motion.span
                initial={{ scale: 0.3, opacity: 0 }}
                animate={{ scale: 1, opacity: 1 }}
                exit={{ scale: 0.3, opacity: 0 }}
                transition={{ type: "spring", bounce: 0.45, duration: 0.35 }}
              >
                <CheckIcon className="size-3.5" strokeWidth={3} />
              </motion.span>
            )}
          </AnimatePresence>
        </span>
        <span className="min-w-0 flex-1 text-[15px] leading-[22px] font-semibold">
          <Title text={item.title} />
        </span>
        {choice.defaultOption === item.id && <Capsule tone="gray">默认</Capsule>}
      </div>
      <Blocks blocks={item.blocks} className="pl-[32px]" />
    </div>
  )
}

function Scenarios({ block }: { block: Block }) {
  const [tab, setTab] = useState(block.items[0]?.id ?? "")
  const current = block.items.find((i) => i.id === tab)
  return (
    <div className="flex flex-col gap-3">
      <div className="-mx-1 overflow-x-auto px-1">
        <Segmented value={tab} onChange={setTab} items={block.items.map((i) => ({ value: i.id, label: plainTitle(i.title) }))} />
      </div>
      <AnimatePresence mode="wait" initial={false}>
        {current && (
          <motion.div key={current.id} {...fade}>
            <Blocks blocks={current.blocks} />
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

function Workaround({ block }: { block: Block }) {
  return (
    <div className="flex flex-col gap-1.5 rounded-xl bg-fill px-3.5 py-3">
      <div className="flex h-5 items-center gap-1.5 text-[13px]">
        <HourglassIcon className="-ml-[3px] size-3.5 shrink-0 text-muted-foreground" strokeWidth={2.2} />
        <span className="font-semibold">{block.title || "过渡做法"}</span>
      </div>
      <Markdown text={block.body} />
      <dl className="flex items-baseline gap-2 text-[13px]">
        <dt className="shrink-0 text-muted-foreground">解除条件</dt>
        <dd>{block.condition}</dd>
      </dl>
    </div>
  )
}
