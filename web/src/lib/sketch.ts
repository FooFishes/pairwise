import { createContext, useContext } from "react"
import { useQuery } from "@tanstack/react-query"

/** usePreset 取常驻进程提供的草图预设; 预设随 pair 一起发布, 工作台只是其中一种显示端. */
export function usePreset() {
  return useQuery({
    queryKey: ["preset"],
    queryFn: async () => {
      const get = async (name: string) => {
        const res = await fetch(`/preset/${name}`)
        if (!res.ok) throw new Error(`无法读取草图预设 ${name}`)
        return res.text()
      }
      const [css, js] = await Promise.all([get("sketch.css"), get("sketch.js")])
      return { css, js }
    },
    staleTime: Infinity,
  })
}

// 草图文档的内容安全策略: 只允许内联的样式与脚本 (预设与草图自带), 不加载任何外部资源, 不发起任何请求.
// unsafe-eval 供预设逐个实例运行草图的脚本; iframe 只有 allow-scripts, 文档是不透明来源, 访问不到工作台.
const csp =
  "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval'; " +
  "img-src data:; font-src data:; media-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'"

// 草图原文以 JSON 放进文档: < 转义后, 原文中的 </script> 等写法不会提前结束容器.
const embed = (s: string) => JSON.stringify(s).replace(/</g, "\\u003c")

export type SketchMode = "try" | "side"

// 属性值放进 HTML 属性前转义.
const attr = (s: string) => s.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;")

/** sketchDoc 组装 iframe 的 srcdoc: 预设样式、草图原文与预设运行时. start 是初始状态, 为空时取草图的第一个状态. */
export function sketchDoc(
  source: string,
  preset: { css: string; js: string },
  mode: SketchMode,
  dark: boolean,
  token: string,
  start: string,
): string {
  return (
    `<!doctype html><html mode="${mode}" theme="${dark ? "dark" : "light"}" token="${token}" start="${attr(start)}"><head><meta charset="utf-8">` +
    `<meta http-equiv="Content-Security-Policy" content="${csp}">` +
    `<style>${preset.css}</style></head><body>` +
    `<script type="application/json" id="sk-source">${embed(source)}</script>` +
    `<script>${preset.js.replace(/<\/script/gi, "<\\/script")}</script></body></html>`
  )
}

/** SketchMessage 是草图文档发给外框的消息, 见 preset/sketch.js 开头的说明. */
export type SketchMessage = { pair: "sketch"; token: string } & (
  | { type: "ready"; states: string[] }
  | { type: "state"; state: string }
  | { type: "size"; height: number }
  | { type: "hover"; n: string | null }
  | { type: "places"; places: Place[] }
  | { type: "error"; message: string }
  | { type: "leave" }
  | { type: "pick"; n: string | null }
  | { type: "edit"; index: number; old: string; text: string }
)

/** Place 是草图中一个编号元素的位置, 以 iframe 的左上角为原点. */
export type Place = { n: string; x: number; y: number; w: number; h: number }

/** SketchTool 是外框让草图进入的模式: 点选元素写意见, 或直接改写文字. */
export type SketchTool = "" | "note" | "edit"

/** Link 是一个单元内规则与草图之间的编号联动: 当前高亮的编号、高亮来自规则还是草图, 以及草图中各编号元素的位置. */
export type Link = {
  n: string | null
  from: "rule" | "sketch"
  set: (n: string | null, from: "rule" | "sketch") => void
  places: Place[]
  setPlaces: (places: Place[]) => void
}

/** LinkContext 由含草图的单元提供; 不在这样的单元中时为空, 编号只显示不联动. */
export const LinkContext = createContext<Link | null>(null)

export const useLink = () => useContext(LinkContext)
