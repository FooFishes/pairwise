import { useEffect, useMemo, useState } from "react"
import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type QueryKey,
} from "@tanstack/react-query"
import { toast } from "sonner"

import type { MessageInitShape } from "@bufbuild/protobuf"

import { DocKind, InteractionState, type EditPointRequestSchema, type RespondRequestSchema } from "@/gen/pair/v1/pair_pb"
import { client, errorText, isNotFound } from "@/lib/rpc"

export const keys = {
  status: ["status"],
  docs: ["docs"],
  doc: (kind: DocKind, id: string) => ["doc", kind, id],
  // 带上区块哈希, 区块再次改动后重新取确认原文与当前内容.
  diff: (target: string, hash: string) => ["diff", target, hash],
  requests: ["requests"],
} as const

export function useStatus() {
  return useQuery({ queryKey: keys.status, queryFn: () => client.status({}) })
}

export function useDocs() {
  return useQuery({
    queryKey: keys.docs,
    queryFn: async () => (await client.listDocs({})).docs,
  })
}

export function useDoc(kind: DocKind, id: string, enabled = true) {
  return useQuery({
    queryKey: keys.doc(kind, id),
    queryFn: async () => (await client.getDoc({ id, kind })).doc!,
    retry: (count, err) => !isNotFound(err) && count < 1,
    enabled,
  })
}

export function useSectionDiff(target: string, hash: string) {
  return useQuery({
    queryKey: keys.diff(target, hash),
    queryFn: () => client.sectionDiff({ target }),
  })
}

/** useRequests 取全部请求, 新的在前; 已结束的请求供请求视图展示结论. */
export function useRequests() {
  return useQuery({
    queryKey: keys.requests,
    queryFn: async () =>
      (await client.listRequests({ includeClosed: true })).requests.sort((a, b) => Number(b.createdAt - a.createdAt)),
  })
}

export function usePending() {
  const { data } = useRequests()
  return useMemo(() => data?.filter((r) => r.state === InteractionState.PENDING) ?? [], [data])
}

const docKeys: QueryKey[] = [["doc"], keys.docs, ["diff"], keys.status]
const requestKeys: QueryKey[] = [keys.requests, keys.status]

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

export const useConfirm = () => useAction((target: string) => client.confirm({ target }), docKeys)

export const useEdit = () =>
  useAction((v: { target: string; content: string; base: string }) => client.edit(v), docKeys, false)

export const useEditPoint = () =>
  useAction((v: MessageInitShape<typeof EditPointRequestSchema>) => client.editPoint(v), docKeys)

export type Respond = MessageInitShape<typeof RespondRequestSchema>

export const useRespond = () => useAction((v: Respond) => client.respond(v), requestKeys)

/** useEvents 订阅常驻进程的 SSE 事件流并使对应查询失效, 返回连接是否正常. */
export function useEvents(): boolean {
  const qc = useQueryClient()
  const [connected, setConnected] = useState(true)
  useEffect(() => {
    // 断线后浏览器自动重连并携带 Last-Event-ID, 由服务端补发错过的事件; 重连成功时整体刷新, 补齐断线期间的状态.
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
      const ev = JSON.parse(e.data) as { type: string; ids?: string[] }
      invalidateFor(qc, ev.type, ev.ids ?? [])
    }
    return () => es.close()
  }, [qc])
  return connected
}

function invalidateFor(qc: QueryClient, type: string, ids: string[]) {
  const hit = (id: unknown) => ids.length === 0 || ids.includes(id as string)
  switch (type) {
    case "doc_changed":
      void qc.invalidateQueries({ queryKey: keys.docs })
      void qc.invalidateQueries({ queryKey: keys.status })
      void qc.invalidateQueries({
        predicate: ({ queryKey: [k, a, b] }) =>
          (k === "doc" && hit(b)) || (k === "diff" && hit((a as string).split("#")[0])),
      })
      return
    case "request_changed":
      void qc.invalidateQueries({ queryKey: keys.requests })
      void qc.invalidateQueries({ queryKey: keys.status })
      return
    case "branch_changed":
      void qc.invalidateQueries()
  }
}
