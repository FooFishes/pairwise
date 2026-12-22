import { Code, ConnectError, createClient } from "@connectrpc/connect"
import { createConnectTransport } from "@connectrpc/connect-web"

import {
  DaemonService,
  DocKind,
  InteractionKind,
  InteractionState,
  PairService,
  type Block,
  type Interaction,
} from "@/gen/pair/v1/pair_pb"

// 同源调用常驻进程, 开启认证时由会话 Cookie 完成认证.
const transport = createConnectTransport({ baseUrl: window.location.origin })

/** client 调用单个项目的业务接口, 每个请求以 project 字段指明项目. */
export const client = createClient(PairService, transport)

/** daemon 调用常驻进程自身的接口: 进程信息与项目登记. */
export const daemon = createClient(DaemonService, transport)

export type KindName = "module" | "flow"

export const kindNames: Record<KindName, DocKind> = {
  module: DocKind.MODULE,
  flow: DocKind.FLOW,
}

export function kindName(kind: DocKind): KindName {
  return kind === DocKind.FLOW ? "flow" : "module"
}

/** errorText 取出面向用户的错误文案. */
export function errorText(err: unknown): string {
  return ConnectError.from(err).rawMessage
}

export function isNotFound(err: unknown): boolean {
  return ConnectError.from(err).code === Code.NotFound
}

/** isConflict 判断写入是否因 base 过期或与他人改动冲突被拒绝. */
export function isConflict(err: unknown): boolean {
  const code = ConnectError.from(err).code
  return code === Code.Aborted || code === Code.FailedPrecondition
}

/** anchorId 是区块与容器在页面中的锚点, 文件内共享命名空间. */
export function anchorId(id: string): string {
  return `pw-${id}`
}

/** hasBlock 递归判断正文是否含某类预设组件. */
export function hasBlock(blocks: Block[], kind: Block["kind"]): boolean {
  return blocks.some((b) => b.kind === kind || b.items.some((i) => hasBlock(i.blocks, kind)))
}

/** splitTarget 把 doc#sec 拆成文档 ID 与区块 ID. */
export function splitTarget(target: string): [string, string] {
  const [doc, sec = ""] = target.replace(/^@/, "").split("#")
  return [doc, sec.split("/")[0]]
}

export const kindLabels: Record<InteractionKind, string> = {
  [InteractionKind.UNSPECIFIED]: "",
  [InteractionKind.ASK]: "决策",
  [InteractionKind.REVIEW]: "审阅",
}

/** stateLabel 是已结束请求的结论文案. */
export function stateLabel(r: Interaction): string {
  switch (r.state) {
    case InteractionState.PENDING:
      return "等待回应"
    case InteractionState.CANCELLED:
      return "已取消"
    case InteractionState.SKIPPED:
      return r.ask?.defaultOption ? "已采用默认方案" : "暂不决定"
  }
  if (r.kind === InteractionKind.REVIEW) return "已审阅"
  return r.answer?.picks.length ? "已选择" : "已回复"
}

export const outcomeLabels: Record<string, string> = {
  confirmed: "已确认",
  edited: "已编辑",
  noted: "已附意见",
  pending: "仍待核对",
  untouched: "未改动",
}
