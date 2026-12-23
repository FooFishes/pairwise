import { DocMap } from "@/components/doc-map"
import { useDocs } from "@/lib/queries"

/** MapView 是占满主区的文档地图. */
export function MapView() {
  const docs = useDocs().data
  if (!docs) return null
  if (docs.length === 0) return <p className="py-24 text-center text-[15px] text-muted-foreground">暂无文档</p>
  return <DocMap docs={docs} className="hairline-t size-full" />
}
