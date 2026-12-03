---
id: contract
scope:
  - "proto/**"
  - "gen/**"
  - "web/src/gen/**"
  - "buf.yaml"
  - "buf.gen.yaml"
sections:
  points:
    confirmed_hash: "753e3e4cce43"
---

# 接口契约

ConnectRPC 契约是常驻进程对外接口的唯一事实源，分为两个服务：`DaemonService` 是常驻进程自身的接口（进程信息、项目登记与路径补全），`PairService` 是单个项目内的接口，每个请求消息都以 `project` 字段携带项目 ID。`buf generate` 同时生成 Go 与 TypeScript 代码，生成代码只重新生成、不手改。

## 条目 <!-- #points -->

- `Section.points` 为条目树：`Point {hash, pending, marker, block, children}`。`marker` 是列表项的标记（无序为 `•`，有序为 `1.` 形式，非列表项为空），`block` 是条目自身的内容块。
- `Section.hash` 为区块全文哈希，供界面判断内容是否变化。
- `DocSummary`、`StatusResponse` 与 `ReviewSection` 以 `point_count` 给出待核对条目数。
- `EditPoint(EditPointRequest {target, point, op, index, old_value, value})` 返回 `{doc_id, base}`；`op` 取 `ACCEPT`、`REMOVE` 或 `SET_VALUE`，`index` 是条目自身文字中行内代码的序号。
