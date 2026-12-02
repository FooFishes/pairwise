# DX 重构阶段 1：文档变更交接

阶段 1 只修改文档，不动代码。新版产品形态与工程约定已写入：

- [docs/pair_product_design.md](../docs/pair_product_design.md)：产品形态与架构。
- [docs/plan.md](../docs/plan.md)：唯一事实源，含阶段 2 顺序、RPC 契约、CLI / MCP 清单、SQLite 迁移、Web 布局与验收标准。
- [docs/tech_stack.md](../docs/tech_stack.md)：新增 MCP SDK、桌面通知与就地编辑器的选型。

代码仍是重构前的实现，阶段 2 按 plan.md 第 2 节的五步落地。

## 删减清单

- **伪异步反馈队列**：暂存区（Stage）、发送（Trigger）、立即转向（Steer）、`drain`、`--resolves`、`--no-change`、`.pair/decisions/*.md` 及其生命周期；`check --strict` 中残留问题文件的规则；合并驱动中的问题文档分支。
- **状态**：`retracted`（撤回假设与「知晓」）、`CHANGED` 状态；四种角标收敛为两层：已确认 / 待核对。
- **会话锁与门禁**：`bind`、会话短码、`--preserve`、`skip-update`、`pair session state`、`prepare-commit-msg` / `commit-msg` 钩子、`Pair-Skip` trailer、`pair git-hook`、`init --git-hooks`、Claude Code 的 `before-stop` 拦截。
- **为上述功能服务的 Hook**：`session-start`（含 `CwdChanged`）、`prompt-submit`、`after-tool`、`session-end`。保留 `before-tool`，只做 `.pair/**` 写保护。
- **界面**：右侧整栏（暂存区 / 待闭环 / 会话绑定）、`960px` 固定最小宽度、问题文档分组、四种状态角标、区块改动后默认退回纯文本字词差异。
- **RPC**：`WaitDecision`、`Drain`、`StageDecide`、`StageNote`、`StageRemove`、`ListFeedback`、`AckRetracted`、`Trigger`、`Bind`、`SkipUpdate`、`SetSessionState`、`ListSessions`；消息 `Feedback*`、`Decision`、`TargetProgress`、`Session`、`BoundDoc`。
- **SQLite**：第 3 条迁移删除 `feedback / bindings / turns / skips / sessions`，清空 `events`，新建 `requests`。

## 新闭环与接口对照表

| 场景 | 旧闭环 | 新闭环 | CLI | MCP 工具 | RPC |
| --- | --- | --- | --- | --- | --- |
| 决策拍板 | `ask` 写 decisions → 暂存 → Trigger → `drain` → `--resolves` | 提交决策卡片并阻塞；开发者点选方案（可附备注）、自定义回复或「按默认 / 暂不决定」，结果立即返回当前会话 | `pair ask`、`pair wait` | `ask` | `Ask`、`Wait`、`Respond` |
| 文档过目 | 无 | 发起阻塞过目；开发者就地修改、确认区块或附意见，点「通过 / 继续」把改动与意见带回 | `pair review`、`pair wait` | `review` | `Review`、`Wait`、`Respond` |
| 等待列表 | 右栏会话绑定 | 顶栏一等入口展示等待回应的阻塞会话；新请求触发桌面通知 | — | — | `ListRequests`、SSE `request_changed` |
| Agent 写文档 | `update --base [--resolves]`，或依赖绑定基准 | `update --base`，三路合并，`--base` 必填 | `pair update` | `update` | `Update` |
| 人改文档 | 批注工单让 Agent 改 | 工作台就地编辑正文与假设，落盘即已确认 | — | — | `Edit` |
| 确认 | `stage confirm`，清空 retracted | 确认区块并清空其假设 | `pair confirm` | — | `Confirm` |
| 旧项目迁移 | 全仓迁移，区块全部未确认 | 先建骨架、按模块渐进补齐；首次从已有代码抽出的区块以基线确认态入库 | `pair update --baseline` | `update{baseline}` | `Update` |
| 兜底检查 | `commit-msg` 钩子 + `Pair-Skip` | CI / PR 中显式执行 | `pair check --diff` | — | — |
| 读文档 | `show / lookup / list / status` | 不变，区块附两层状态标注 | 同名 | `show`、`lookup`、`list`、`status` | 同名 |
| 写保护 | `before-tool` 兼管转向与绑定提示 | `before-tool` 只拒绝编辑工具写入 `.pair/**` | `pair hook before-tool` | — | `Hook` |

## Prompt 未写明、按最小读法补齐的实现细节

以下是落地所需、Prompt 没有规定的细节，均已写入 plan.md，阶段 2 按此实现：

- 请求 ID 为 `r-<n>`；会话标签取 MCP 子进程的 `CLAUDE_CODE_SESSION_ID`，CLI 取 `--session` / `PAIR_SESSION_ID`。
- 请求状态只有 `pending → answered | skipped`，只有开发者的回应会结束请求。
- CLI 单次等待沿用 `ask_wait_timeout_secs`（默认 90 秒），超时返回续等命令 `pair wait <request-id>`，请求保持等待。
- 已确认区块被 Agent 改动后保留原 `confirmed_hash`，转为待核对，可按需查看相对确认原文的字词差异。
- `--baseline` 作用于本次新增的区块（新建文档即全部区块），以支持先建骨架再补齐。
- `review` 为每个区块返回 `noted / edited / confirmed / untouched` 判定、意见、人工编辑差异与最新 base。
- `pair mcp` 不按构建指纹重启常驻进程，避免与新 CLI 来回重启。

## 阶段 2 实现前需实测

Claude Code 文档记载的三项宿主行为可能影响 MCP 阻塞调用（plan.md 4.11）：超过 120 秒的 MCP 调用默认自动转为后台（`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS`）；stdio 服务默认 30 分钟无活动即中断（`CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`）；按 Esc 中断时是否通知 MCP Server。

## 阶段 2 需同步改写、本阶段未动的文件

AGENTS.md、README.md、`plugin/claude-code/skills/pair/SKILL.md`、`plugin/claude-code/hooks/hooks.json`、`scripts/accept-claude.sh`、`testdata/script/*.txtar`。
