import { useState } from "react"
import { EllipsisIcon } from "lucide-react"

import { LargeTitle, Segmented } from "@/components/kit"
import { MenuButton } from "@/components/menu"
import { NewDoc } from "@/components/new-doc"
import { Button } from "@/components/ui/button"
import { NoteState } from "@/gen/pair/v1/pair_pb"
import { useNav, type Tab } from "@/lib/nav"
import { downloadMarkdown } from "@/lib/export"
import { useNotes, useProject, useProjects, useStatus } from "@/lib/queries"
import { copy } from "@/lib/ui"

/** ProjectTabs 是项目内总览、地图、改动、意见与校验五个视图共用的页头: 项目名、分支与切换视图的分段控件. */
export function ProjectTabs({ tab }: { tab: Tab }) {
  const { go } = useNav()
  const project = useProject()
  const [creating, setCreating] = useState(false)
  const p = useProjects().data?.find((p) => p.id === project)
  const name = p?.name
  const status = useStatus().data
  const problems = (status?.errorCount ?? 0) + (status?.warningCount ?? 0)
  const queued = useNotes().data?.notes.filter((n) => n.state === NoteState.QUEUED).length ?? 0
  return (
    <div className="flex flex-col gap-4">
      <LargeTitle title={name ?? "项目"} subtitle={status?.branch} />
      <div className="flex items-center gap-2">
        <Segmented
          value={tab}
          onChange={(v) => go({ view: v, project })}
          items={[
            { value: "project", label: "总览" },
            { value: "map", label: "地图" },
            { value: "changes", label: "改动" },
            { value: "notes", label: "意见", count: queued > 0 ? queued : undefined },
            { value: "check", label: "校验", count: problems > 0 ? problems : undefined },
          ]}
        />
        <MenuButton
          actions={[
            { label: "新建文档…", onSelect: () => setCreating(true) },
            { label: "下载全部文档为 Markdown", separated: true, onSelect: () => void downloadMarkdown(project, [], name ?? project) },
            { label: "复制路径", separated: true, onSelect: () => p && copy(p.root, "已复制路径") },
          ]}
        >
          <Button variant="ghost" size="icon" aria-label="更多操作" className="ml-auto rounded-full">
            <EllipsisIcon />
          </Button>
        </MenuButton>
      </div>
      <NewDoc open={creating} onOpenChange={setCreating} />
    </div>
  )
}
