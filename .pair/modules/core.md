---
id: core
scope:
  - "internal/core/**"
sections:
  points:
    confirmed_hash: "bb8b6ee4c44a"
---

# 业务核心

常驻进程托管的单个项目的全部业务操作，每个打开的项目一个实例，直接实现生成的 `PairServiceHandler`：文档读写与确认、源码反查、决策与审阅等阻塞请求及其等待者，以及每次请求前对分支与磁盘内容的校准。

## 待核对条目与条目操作 <!-- #points -->

- `Update`
  - 只对已有 `confirmed_hash` 的区块自动标记待核对条目，输入中的 `pending` 与 `confirmed_hash` 一律忽略。
  - Agent 补充的条目不影响区块的已确认状态；改动或删去已确认的文字，区块转为待核对。
- `Confirm`：`confirmed_hash` 写为区块全文哈希，清空 `pending`。
- `Edit`：目标区块与内容变化的区块按全文确认并清空 `pending`。
- `EditPoint`：工作台对单个条目的操作，条目以哈希定位，条目已变化时以 `Aborted` 拒绝。
  - `ACCEPT`：把待核对条目并入确认内容；条目不在待核对中时以 `FailedPrecondition` 拒绝。
  - `REMOVE`：把条目连同下级从正文删去。
  - `SET_VALUE`：改写条目自身文字中的一个行内代码，同时接受该条目或包含它的最近一个待核对条目；旧值不符或新值非法时以 `InvalidArgument` 拒绝。
  - 操作前区块为已确认时，按操作后的内容刷新 `confirmed_hash` 与确认原文；为待核对时不动 `confirmed_hash`，其余未核对的改动仍需确认区块。
  - 包含被操作条目的待核对上级内容随之变化，按位置换成新哈希后继续待核对。
- 计数：`point_count` 只数已确认区块内最外层的待核对条目，待核对区块中的条目随区块核对。
- 审阅：起点时待核对或带待核对条目的区块，回应时已确认且没有待核对条目，判为 `confirmed`。
