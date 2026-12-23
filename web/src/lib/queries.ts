import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react"
import {
  keepPreviousData,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type QueryClient,
  type QueryKey,
  type UseQueryResult,
} from "@tanstack/react-query"
import { toast } from "sonner"

import type { MessageInitShape } from "@bufbuild/protobuf"

import {
  DocKind,
  InteractionState,
  type AddNoteRequestSchema,
  type EditPointRequestSchema,
  NoteMethod,
  PointOp,
  type Doc,
  type Interaction,
  type Project,
  type RespondRequestSchema,
  type StatusResponse,
} from "@/gen/pair/v1/pair_pb"
import { client, daemon, errorText, isNotFound } from "@/lib/rpc"

/** ProjectContext 是当前子树所属的项目 ID, 项目内的查询与写操作都从它取项目; 不在任何项目中时为空串. */
export const ProjectContext = createContext("")

export const useProject = () => useContext(ProjectContext)

// 项目内的查询键都以 ["p", <project>] 开头, 事件按项目失效.
export const keys = {
  daemon: ["daemon"],
  settings: ["settings"],
  projects: ["projects"],
  dirs: (prefix: string) => ["dirs", prefix],
  project: (project: string) => ["p", project],
  status: (project: string) => ["p", project, "status"],
  docs: (project: string) => ["p", project, "docs"],
  doc: (project: string, kind: DocKind, id: string) => ["p", project, "doc", kind, id],
  // 带上区块哈希, 区块再次改动后重新取确认原文与当前内容.
  diff: (project: string, target: string, hash: string) => ["p", project, "diff", target, hash],
  requests: (project: string) => ["p", project, "requests"],
  notes: (project: string) => ["p", project, "notes"],
  changes: (project: string) => ["p", project, "changes"],
  sessions: (project: string) => ["p", project, "sessions"],
  check: (project: string) => ["p", project, "check"],
  lookup: (project: string, path: string) => ["p", project, "lookup", path],
  search: (project: string, query: string) => ["p", project, "search", query],
} as const

export function useDaemon() {
  return useQuery({ queryKey: keys.daemon, queryFn: () => daemon.ping({}) })
}

export function useSettings() {
  return useQuery({ queryKey: keys.settings, queryFn: async () => (await daemon.getSettings({})).settings! })
}

/** useUpdateSettings 应用工作台的访问设置, 错误由调用方就地展示. */
export const useUpdateSettings = () =>
  useAction((v: { host: string; auth: boolean }) => daemon.updateSettings(v), [keys.settings], false)

export function useProjects() {
  return useQuery({
    queryKey: keys.projects,
    queryFn: async () => (await daemon.listProjects({})).projects,
  })
}

/** useDirs 按路径前缀列出目录, 输入变化期间保留上一次的结果, 列表不闪烁. */
export function useDirs(prefix: string) {
  return useQuery({
    queryKey: keys.dirs(prefix),
    queryFn: async () => (await daemon.listDirs({ prefix })).dirs,
    placeholderData: keepPreviousData,
    retry: false,
  })
}

// 未找到 (项目未登记、文档不存在) 不会因重试而改变, 其他错误重试一次.
const retryUnlessNotFound = (count: number, err: unknown) => !isNotFound(err) && count < 1

const statusQuery = (project: string) => ({
  queryKey: keys.status(project),
  queryFn: () => client.status({ project }),
})

// 全部请求, 新的在前; 已结束的请求供请求视图展示结论.
const requestsQuery = (project: string) => ({
  queryKey: keys.requests(project),
  queryFn: async () =>
    (await client.listRequests({ project, includeClosed: true })).requests.sort((a, b) => Number(b.createdAt - a.createdAt)),
})

export function useStatus() {
  const project = useProject()
  return useQuery({ ...statusQuery(project), retry: retryUnlessNotFound, enabled: !!project })
}

/** useStatuses 取多个项目的状态, 与 projects 一一对应. */
export function useStatuses(projects: Project[]): UseQueryResult<StatusResponse>[] {
  return useQueries({ queries: projects.map((p) => ({ ...statusQuery(p.id), enabled: !p.error })) })
}

export function useDocs() {
  const project = useProject()
  return useQuery({
    queryKey: keys.docs(project),
    queryFn: async () => (await client.listDocs({ project })).docs,
    retry: retryUnlessNotFound,
    enabled: !!project,
  })
}

const docQuery = (project: string, kind: DocKind, id: string) => ({
  queryKey: keys.doc(project, kind, id),
  queryFn: async () => (await client.getDoc({ project, id, kind })).doc!,
  retry: retryUnlessNotFound,
})

export function useDoc(kind: DocKind, id: string, enabled = true) {
  const project = useProject()
  return useQuery({ ...docQuery(project, kind, id), enabled })
}

/** useDocsById 取多篇文档, 键为文档 ID; 已不存在的文档不在结果中. 全部取回之前返回 undefined. */
export function useDocsById(ids: string[]): Map<string, Doc> | undefined {
  const project = useProject()
  const all = useDocs().data
  const found = all?.filter((d) => ids.includes(d.id)) ?? []
  const docs = useQueries({ queries: found.map((d) => docQuery(project, d.kind, d.id)) })
  if (!all || docs.some((q) => q.isPending)) return undefined
  return new Map(docs.flatMap((q) => (q.data ? [[q.data.id, q.data] as const] : [])))
}

export function useSectionDiff(target: string, hash: string) {
  const project = useProject()
  return useQuery({
    queryKey: keys.diff(project, target, hash),
    queryFn: () => client.sectionDiff({ project, target }),
  })
}

/** useRequests 取当前项目的全部请求. */
export function useRequests() {
  const project = useProject()
  return useQuery({ ...requestsQuery(project), enabled: !!project })
}

/** Scoped 是带所属项目的请求: 请求编号只在项目内唯一. */
export type Scoped = { project: Project; request: Interaction }

/** scopedKey 是请求跨项目的唯一标识. */
export const scopedKey = (s: Scoped) => `${s.project.id}/${s.request.id}`

/** useAllRequests 汇总全部已打开项目的请求, 新的在前; 任一项目尚未取回时 data 为 undefined. */
export function useAllRequests(): { data: Scoped[] | undefined } {
  const projects = useProjects()
  const open = useMemo(() => projects.data?.filter((p) => !p.error), [projects.data])
  const combine = useCallback(
    (results: UseQueryResult<Interaction[]>[]) => {
      // 取不回请求的项目不拖住其他项目.
      if (!open || results.some((r) => r.isPending)) return { data: undefined }
      const data = results.flatMap((r, i) => (r.data ?? []).map((request) => ({ project: open[i], request })))
      return { data: data.sort((a, b) => Number(b.request.createdAt - a.request.createdAt)) }
    },
    [open],
  )
  return useQueries({ queries: (open ?? []).map((p) => requestsQuery(p.id)), combine })
}

/** usePending 是全部项目中等待回应的请求, 等得最久的在前. 侧栏、待办与前后切换都按这个顺序. */
export function usePending(): Scoped[] {
  const { data } = useAllRequests()
  return useMemo(() => data?.filter((s) => s.request.state === InteractionState.PENDING).reverse() ?? [], [data])
}

const docKeys = (p: string): QueryKey[] => [
  [...keys.project(p), "doc"],
  keys.docs(p),
  [...keys.project(p), "diff"],
  keys.status(p),
  keys.check(p),
  [...keys.project(p), "lookup"],
  [...keys.project(p), "search"],
]
const requestKeys = (p: string): QueryKey[] => [keys.requests(p), keys.status(p), keys.sessions(p)]

/** useAction 包装写操作: 成功后立即失效相关查询, 不等 SSE 事件. toastErrors 为假时由调用方自行展示错误. */
function useAction<V, R>(fn: (v: V) => Promise<R>, invalidate: QueryKey[], toastErrors = true) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      for (const queryKey of invalidate) void qc.invalidateQueries({ queryKey })
    },
    onError: (err) => {
      if (toastErrors) toast.error(errorText(err))
    },
  })
}

/** Write 是对一篇文档的一次写入, base 是写入后的基准哈希, previous 是写入前的. */
type Write = { docId: string; base: string; previous: string }

/** Step 是工作台的一次操作, 重命名分组时写入多篇文档. */
type Step = { project: string; writes: Write[]; name: string }

// 本标签页中可以撤销的写入, 新的在后.
const steps: Step[] = []

async function undo(qc: QueryClient, step: Step) {
  steps.splice(steps.indexOf(step) >>> 0, 1)
  try {
    for (const { docId, base, previous } of step.writes) await client.undo({ project: step.project, docId, base, previous })
    // 与原提示同一个 id, 显式去掉其中的「撤销」.
    toast(`已撤销${step.name}`, { id: "undo", action: undefined })
  } catch (err) {
    toast.error(errorText(err).split("\n")[0], { id: "undo", action: undefined })
  }
  for (const queryKey of docKeys(step.project)) void qc.invalidateQueries({ queryKey })
}

/** useUndo 撤销当前项目中最近一次写入, 没有可撤销的写入时返回假. */
export function useUndo(): () => boolean {
  const qc = useQueryClient()
  const project = useProject()
  return useCallback(() => {
    const step = steps.findLast((s) => s.project === project)
    if (step) void undo(qc, step)
    return !!step
  }, [qc, project])
}

/** useWrite 包装对文档的写操作: 记下这次写入供 ⌘Z 撤销. notice 为真时提示并给出「撤销」. */
function useWrite<V>(
  fn: (v: V) => Promise<Write | Write[]>,
  describe: (v: V) => { name: string; notice?: boolean },
  toastErrors = true,
) {
  const qc = useQueryClient()
  const project = useProject()
  return useAction(
    async (v: V) => {
      const writes = [await fn(v)].flat().filter((w) => w.previous && w.previous !== w.base)
      if (writes.length === 0) return
      const { name, notice } = describe(v)
      const step = { project, writes, name }
      steps.push(step)
      if (notice) toast(`已${name}`, { id: "undo", action: { label: "撤销", onClick: () => void undo(qc, step) } })
    },
    docKeys(project),
    toastErrors,
  )
}

export function useConfirm() {
  const project = useProject()
  return useWrite(
    (target: string) => client.confirm({ project, target }),
    (target) => ({ name: target.includes("#") ? "确认" : "确认全部区块", notice: true }),
  )
}

/** useSetGroup 设置一篇或多篇文档的分组, group 为空时移出分组. */
export function useSetGroup() {
  const project = useProject()
  return useWrite(
    async (v: { ids: string[]; group: string; renamed?: boolean }) => {
      const writes: Write[] = []
      for (const docId of v.ids) writes.push(await client.setGroup({ project, docId, group: v.group }))
      return writes
    },
    (v) => ({ name: v.renamed ? "重命名分组" : v.group ? `移到「${v.group}」` : "移出分组", notice: true }),
  )
}

export function useEdit() {
  const project = useProject()
  return useWrite(
    (v: { target: string; content: string; base: string }) => client.edit({ project, ...v }),
    () => ({ name: "保存并确认", notice: true }),
    false,
  )
}

/** useCreateDoc 在工作台新建骨架文档, 错误由调用方就地展示. */
export function useCreateDoc() {
  const project = useProject()
  return useAction(
    (v: { kind: "module" | "flow"; id: string; title: string }) =>
      client.edit({ project, target: v.id, kind: v.kind, content: `---\nid: ${v.id}\n---\n\n# ${v.title || v.id}\n` }),
    docKeys(project),
    false,
  )
}

/** useDeleteDoc 在工作台删除文档及其草图, 不记入改动. */
export function useDeleteDoc() {
  const project = useProject()
  return useAction(
    (v: { id: string; base: string }) => client.delete({ project, targets: [v], workbench: true }),
    docKeys(project),
    false,
  )
}

const pointOps: Record<PointOp, string> = {
  [PointOp.UNSPECIFIED]: "",
  [PointOp.ACCEPT]: "接受",
  [PointOp.REMOVE]: "移除",
  [PointOp.SET_VALUE]: "改写",
  [PointOp.SET_TEXT]: "改写",
  [PointOp.MOVE]: "移动",
}

export function useEditPoint() {
  const project = useProject()
  return useWrite(
    (v: { op: PointOp } & MessageInitShape<typeof EditPointRequestSchema>) => client.editPoint({ ...v, project }),
    (v) => ({ name: pointOps[v.op], notice: v.op === PointOp.REMOVE }),
  )
}

/** useNotes 取当前项目的意见与整理好的文字. */
export function useNotes() {
  const project = useProject()
  return useQuery({
    queryKey: keys.notes(project),
    queryFn: () => client.listNotes({ project }),
    enabled: !!project,
  })
}

export function useAddNote() {
  const project = useProject()
  return useAction((v: MessageInitShape<typeof AddNoteRequestSchema>) => client.addNote({ ...v, project }), [keys.notes(project)])
}

export function useEditNote() {
  const project = useProject()
  return useAction((v: { id: string; text: string }) => client.editNote({ ...v, project }), [keys.notes(project)])
}

export function useDeleteNote() {
  const project = useProject()
  return useAction((id: string) => client.deleteNote({ project, id }), [keys.notes(project)])
}

/** useDeliverNotes 把复制出去的意见标为已送达. */
export function useDeliverNotes() {
  const project = useProject()
  return useAction((ids: string[]) => client.deliverNotes({ project, ids, method: NoteMethod.COPY }), [keys.notes(project)])
}

/** useCheck 校验当前项目的全部文档. */
export function useCheck() {
  const project = useProject()
  return useQuery({
    queryKey: keys.check(project),
    queryFn: async () => (await client.check({ project })).diagnostics,
    enabled: !!project,
  })
}

/** useLookup 查找源码路径所属的模块文档, path 为空时不查询. */
export function useLookup(path: string) {
  const project = useProject()
  return useQuery({
    queryKey: keys.lookup(project, path),
    queryFn: async () => (await client.lookup({ project, paths: [path] })).results[0],
    enabled: !!project && !!path,
    placeholderData: keepPreviousData,
    retry: false,
  })
}

/** useSearch 在当前项目的文档正文中查找关键词; 不在项目中时查找全部项目. */
export function useSearch(query: string) {
  const current = useProject()
  const all = useProjects().data
  const projects = all?.filter((p) => !p.error && (!current || p.id === current)) ?? []
  const results = useQueries({
    queries: projects.map((p) => ({
      queryKey: keys.search(p.id, query),
      queryFn: async () => (await client.search({ project: p.id, query })).hits,
      enabled: !!query,
      placeholderData: keepPreviousData,
      retry: false,
    })),
  })
  return query ? projects.flatMap((project, i) => (results[i].data ?? []).map((hit) => ({ project, hit }))) : []
}

/** useChanges 取 Agent 最近的改动, 新的在前. */
export function useChanges() {
  const project = useProject()
  return useQuery({
    queryKey: keys.changes(project),
    queryFn: async () => (await client.listChanges({ project })).changes,
    enabled: !!project,
  })
}

/** useSessions 取正在工作的会话; 是否正在工作随时间变化, 每分钟重新取一次. */
export function useSessions() {
  const project = useProject()
  return useQuery({
    queryKey: keys.sessions(project),
    queryFn: async () => (await client.listSessions({ project })).sessions,
    enabled: !!project,
    refetchInterval: 60_000,
  })
}

/** useEditSketch 改写草图中的一段文字. */
export function useEditSketch() {
  const project = useProject()
  return useWrite(
    (v: { target: string; index: number; oldText: string; text: string }) => client.editSketch({ ...v, project }),
    () => ({ name: "改写" }),
  )
}

export type Respond = MessageInitShape<typeof RespondRequestSchema>

export function useRespond() {
  const project = useProject()
  // 审阅的回应同时确认区块并送达意见.
  return useAction((v: Respond) => client.respond({ ...v, project }), [...requestKeys(project), ...docKeys(project), keys.notes(project)])
}

/** useAddProject 登记 dir 所在的工作树, init 为真时先初始化; 错误由调用方就地展示. */
export const useAddProject = () =>
  useAction(async (v: { dir: string; init?: boolean }) => (await daemon.openProject(v)).project!, [keys.projects], false)

export const useRemoveProject = () => useAction((id: string) => daemon.removeProject({ id }), [keys.projects])

/** useEvents 订阅常驻进程的 SSE 事件流并使对应查询失效, 返回连接是否正常. */
export function useEvents(): boolean {
  const qc = useQueryClient()
  const [connected, setConnected] = useState(true)
  useEffect(() => {
    // 全部项目共用一条实时事件流, 不补发: 断线后浏览器自动重连, 重连成功时整体刷新, 补齐断线期间的状态.
    const es = new EventSource("/events")
    let lost = false
    es.onopen = () => {
      if (lost) void qc.invalidateQueries()
      lost = false
      setConnected(true)
    }
    es.onerror = () => {
      lost = true
      setConnected(false)
    }
    es.onmessage = (e: MessageEvent<string>) => {
      const ev = JSON.parse(e.data) as { type: string; project?: string; ids?: string[] }
      invalidateFor(qc, ev.type, ev.project ?? "", ev.ids ?? [])
    }
    return () => es.close()
  }, [qc])
  return connected
}

function invalidateFor(qc: QueryClient, type: string, project: string, ids: string[]) {
  const hit = (id: unknown) => ids.length === 0 || ids.includes(id as string)
  switch (type) {
    case "projects_changed":
      void qc.invalidateQueries({ queryKey: keys.projects })
      return
    case "doc_changed":
      void qc.invalidateQueries({ queryKey: keys.docs(project) })
      void qc.invalidateQueries({ queryKey: keys.status(project) })
      void qc.invalidateQueries({ queryKey: keys.changes(project) })
      void qc.invalidateQueries({ queryKey: keys.sessions(project) })
      void qc.invalidateQueries({ queryKey: keys.check(project) })
      void qc.invalidateQueries({ queryKey: [...keys.project(project), "lookup"] })
      void qc.invalidateQueries({
        queryKey: keys.project(project),
        predicate: ({ queryKey: [, , k, a, b] }) =>
          (k === "doc" && hit(b)) || (k === "diff" && hit((a as string).split("#")[0])),
      })
      return
    case "request_changed":
      void qc.invalidateQueries({ queryKey: keys.requests(project) })
      void qc.invalidateQueries({ queryKey: keys.status(project) })
      void qc.invalidateQueries({ queryKey: keys.sessions(project) })
      return
    case "note_changed":
      void qc.invalidateQueries({ queryKey: keys.notes(project) })
      return
    case "branch_changed":
      void qc.invalidateQueries({ queryKey: keys.project(project) })
  }
}
