import { toast } from "sonner"

import { client, errorText } from "@/lib/rpc"
import { copyLater } from "@/lib/ui"

/** exportMarkdown 取 pair export 的结果: ids 为空时导出全部文档, 多篇文档按顺序拼成一份. */
async function exportMarkdown(project: string, ids: string[]): Promise<string> {
  const { docs } = await client.export({ project, ids })
  return docs.map((d) => d.markdown.trimEnd()).join("\n\n") + "\n"
}

/** copyMarkdown 把导出的 Markdown 写入剪贴板. */
export const copyMarkdown = (project: string, ids: string[]) => copyLater(exportMarkdown(project, ids), "已复制为 Markdown")

/** downloadMarkdown 把导出的 Markdown 存为 name.md. */
export async function downloadMarkdown(project: string, ids: string[], name: string) {
  let text: string
  try {
    text = await exportMarkdown(project, ids)
  } catch (err) {
    toast.error(errorText(err))
    return
  }
  const a = document.createElement("a")
  a.href = URL.createObjectURL(new Blob([text], { type: "text/markdown;charset=utf-8" }))
  a.download = `${name}.md`
  a.click()
  URL.revokeObjectURL(a.href)
}
