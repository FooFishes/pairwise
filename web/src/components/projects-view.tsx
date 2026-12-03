import { useState } from "react"
import { AnimatePresence, motion } from "motion/react"
import { ChevronRightIcon, FolderIcon, PlusIcon } from "lucide-react"
import { cn } from "cn"

import { AddProject } from "@/components/add-project"
import { ArmedButton, Group, LargeTitle, PathText } from "@/components/kit"
import { Meta } from "@/components/request-parts"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { Project, StatusResponse } from "@/gen/pair/v1/pair_pb"
import { useNav } from "@/lib/nav"
import { useDaemon, usePending, useProjects, useRemoveProject, useStatuses } from "@/lib/queries"
import { duration, useNow } from "@/lib/time"
import { fade } from "@/lib/ui"

/** ProjectsView 是项目总览: 列出登记的项目及其分支、文档与待办数量, 可添加与移除项目, 底部是常驻进程的运行信息. */
export function ProjectsView() {
  const q = useProjects()
  const projects = q.data ?? []
  const statuses = useStatuses(projects)
  const pending = usePending()
  const [adding, setAdding] = useState(false)

  if (q.isPending) {
    return (
      <div className="flex flex-col gap-3 pt-1">
        <Skeleton className="h-8 w-24" />
        <Skeleton className="mt-5 h-40 rounded-2xl" />
      </div>
    )
  }

  return (
    <div className="flex flex-col">
      <LargeTitle title="项目" />
      <AnimatePresence initial={false} mode="popLayout">
        {projects.length === 0 ? (
          <motion.div key="empty" {...fade} className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
            <FolderIcon className="size-10 text-tertiary" strokeWidth={1.4} />
            <p className="text-[15px]">暂无项目</p>
            <Button variant="tinted" className="mt-1" onClick={() => setAdding(true)}>
              <PlusIcon strokeWidth={2.4} />
              添加项目…
            </Button>
          </motion.div>
        ) : (
          <motion.div key="list" {...fade} className="mt-5">
            <Group>
              <AnimatePresence initial={false}>
                {projects.map((p, i) => (
                  <Row
                    key={p.id}
                    project={p}
                    status={statuses[i]?.data}
                    waiting={pending.filter((s) => s.project.id === p.id).length}
                  />
                ))}
              </AnimatePresence>
              <button
                type="button"
                onClick={() => setAdding(true)}
                className="flex h-11 w-full cursor-default items-center gap-3 pl-4 text-left text-[15px] text-primary outline-none transition-colors duration-150 hover:bg-fill focus-visible:bg-fill active:bg-muted"
              >
                <span className="inline-flex size-[30px] shrink-0 items-center justify-center">
                  <PlusIcon className="size-[18px]" strokeWidth={2.2} />
                </span>
                添加项目…
              </button>
            </Group>
          </motion.div>
        )}
      </AnimatePresence>
      <Daemon />
      <AddProject open={adding} onOpenChange={setAdding} />
    </div>
  )
}

/** Row 是一个项目: 名称、路径与状态, 悬停时可移除; 打不开的项目以原因代替状态. */
function Row({ project: p, status, waiting }: { project: Project; status?: StatusResponse; waiting: number }) {
  const { go } = useNav()
  const remove = useRemoveProject()
  const open = () => go({ view: "project", project: p.id })
  return (
    <motion.div
      layout="position"
      initial={{ opacity: 0, height: 0 }}
      animate={{ opacity: 1, height: "auto" }}
      exit={{ opacity: 0, height: 0 }}
      className="group/row overflow-hidden"
    >
      <div
        role="link"
        tabIndex={0}
        onClick={open}
        onKeyDown={(e) => {
          if (e.key === "Enter") open()
        }}
        className="flex cursor-default items-center gap-3 pl-4 outline-none transition-colors duration-150 hover:bg-fill focus-visible:bg-fill active:bg-muted"
      >
        <span
          className={cn(
            "inline-flex size-[30px] shrink-0 items-center justify-center rounded-[7px]",
            p.error ? "bg-destructive/12 text-destructive" : "bg-primary/12 text-primary",
          )}
        >
          <FolderIcon className="size-[17px]" strokeWidth={2.2} />
        </span>
        <div className="flex min-w-0 flex-1 items-center gap-2 py-3 pr-2.5 shadow-[inset_0_-0.5px_0_var(--border)]">
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            {/* 移除按钮与等待数挂在名称行, 不挤占路径与状态的宽度. */}
            <div className="flex h-5 items-center gap-2">
              <span className="min-w-0 flex-1 truncate text-[15px] leading-5">{p.name}</span>
              <ArmedButton
                idle="移除"
                armed="确认移除"
                disabled={remove.isPending}
                className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100"
                onConfirm={() => remove.mutate(p.id)}
              />
              {waiting > 0 && (
                <span
                  aria-label={`${waiting} 条请求等待回应`}
                  className="min-w-5 shrink-0 rounded-full bg-primary px-1.5 text-center text-[12px] leading-5 font-semibold text-primary-foreground tabular-nums"
                >
                  {waiting}
                </span>
              )}
            </div>
            <PathText path={p.root} />
            {p.error ? (
              <span className="mt-1 text-[13px] leading-[18px] text-destructive">{p.error.split("\n")[0]}</span>
            ) : status ? (
              <Meta items={statusMeta(status)} className="mt-1" />
            ) : (
              <Skeleton className="mt-1 h-[18px] w-44" />
            )}
          </div>
          <ChevronRightIcon className="size-4 shrink-0 text-tertiary" strokeWidth={2.4} />
        </div>
      </div>
    </motion.div>
  )
}

function statusMeta(s: StatusResponse): [string, string][] {
  const items: [string, string][] = [
    ["分支", s.branch],
    ["文档", String(s.docs.length)],
    ["待核对", String(s.pendingCount)],
  ]
  if (s.pointCount > 0) items.push(["待核对条目", String(s.pointCount)])
  if (s.errorCount > 0) items.push(["错误", String(s.errorCount)])
  return items
}

/** Daemon 是常驻进程的运行信息. */
function Daemon() {
  const { data } = useDaemon()
  const now = useNow()
  if (!data) return null
  return (
    <Group header="常驻进程" className="mt-8">
      <Meta
        className="px-4 py-3"
        items={[
          ["版本", data.version],
          ["PID", String(data.pid)],
          ["端口", String(data.port)],
          ["已运行", duration(now - Number(data.startedAt))],
        ]}
      />
    </Group>
  )
}
