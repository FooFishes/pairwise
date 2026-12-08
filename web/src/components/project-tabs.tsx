import { Segmented } from "@/components/kit"
import { LargeTitle } from "@/components/kit"
import { NoteState } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useNotes, useProject, useProjects, useStatus } from "@/lib/queries"

type Tab = "project" | "changes" | "notes"

/** ProjectTabs 是项目总览、改动与意见三个视图共用的页头: 项目名、分支与切换三个视图的分段控件. */
export function ProjectTabs({ tab }: { tab: Tab }) {
  const { go } = useNav()
  const project = useProject()
  const name = useProjects().data?.find((p) => p.id === project)?.name
  const branch = useStatus().data?.branch
  const queued = useNotes().data?.notes.filter((n) => n.state === NoteState.QUEUED).length ?? 0
  return (
    <div className="flex flex-col gap-4">
      <LargeTitle title={name ?? "项目"} subtitle={branch} />
      <Segmented
        value={tab}
        onChange={(v) => go({ view: v, project })}
        className="self-start"
        items={[
          { value: "project", label: "总览" },
          { value: "changes", label: "改动" },
          { value: "notes", label: "意见", count: queued > 0 ? queued : undefined },
        ]}
      />
    </div>
  )
}
