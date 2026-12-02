# DX 重构阶段 2：后端实现交接

阶段 2 按 [docs/plan.md](../docs/plan.md) 第 2 节第 1–3 步落地后端：文档模型与存储、核心与 CLI、MCP 与桌面通知。`web/src/` 业务代码、插件与周边文档未动，分别留给阶段 3 与阶段 4。

## 提交

- `c1fc74b docs(plan): 补充取消状态与宿主实测结论`：`cancelled` 状态、ask 的 `targets` / `default_option` 可省略、`pair.db` 路径、宿主实测结论与据此的等待取消设计（4.11）。
- `4fe7bd8 docs(plan): show 在原文之后标注区块状态`：同时补了 `PAIR_NO_NOTIFY` 一行（4.1）。
- `d265293 refactor: 阻塞式 ask 与 review 取代异步反馈队列`：proto、存储、核心、CLI、Hook 与端到端用例。
- `4753c07 feat(mcp): 新增 pair mcp 与阻塞式 ask、review 工具`
- `37fecff test(mcp): 覆盖 pair mcp 不按指纹重启常驻进程`

## 按包的改动

- **proto**：`PairService` 收敛为 plan 4.7 列出的 RPC。新增 `Ask`、`Review`、`Wait`、`Respond`、`ListRequests`、`Edit`，以及 `Interaction`、`AskCard`、`ReviewSpec`、`Answer`、`ReviewOutcome` 等消息。删除反馈队列、决策文档与会话绑定相关的 RPC 和消息。`gen/` 与 `web/src/gen/` 已重新生成。
- **`internal/doc`**：删除决策文档类型、`Front` 的 `targets` / `default_option`、`retracted` 与 `CHANGED` 状态，两层状态的取值与 proto 枚举一致。导出 `SplitFront`，供 CLI 解析决策卡片的 Frontmatter。
- **`internal/repo`**：只加载模块与流程。
- **`internal/check`**：删除 `Pair-Skip` 与决策文档规则。新增 `Card`，校验决策卡片的引用、`targets` 与方案（必须含 `pw:compare`，`default_option` 非空时必须是其中的方案 ID）。`--diff` 结果为 `DiffResult{Changed, Missing}`。
- **`internal/gitx`**：删除提交信息、Git 钩子目录与 trailer 相关的函数。
- **`internal/store`**：
  - 第 3 条迁移删除 `feedback / bindings / turns / skips / sessions` 表，清空 `events`，新建 `requests`。
  - 新增 `CreateRequest`、`Request`、`Requests`、`CloseRequest`。对已结束的请求，`CloseRequest` 返回 `ErrClosed`。
- **`internal/hook`**：只剩 `before-tool` 的解析与拒绝渲染。
- **`internal/core`**：
  - 删除 `feedback.go`、`session.go`。
  - `requests.go` 实现 `Ask`、`Review`、`Wait`、`Respond`、`ListRequests`：
    - 等待者按请求 ID 挂在内存通道上，开发者的回应只唤醒对应的等待者。
    - 超时返回仍在等待的请求。
    - 带 `cancel_on_disconnect` 的调用方断开时，请求标为 `cancelled`。
    - 常驻进程关闭导致的断开（取消原因为 `daemon.ErrShutdown`）返回 `Unavailable`，请求保持 `pending`。
  - `update.go` 区分三种写入：Agent `Update`、`--baseline`、工作台 `Edit`。
  - `before-tool` 只拒绝编辑工具写入 `.pair/**`。
- **`internal/daemon`**：
  - 关闭时以 `ErrShutdown` 取消请求上下文。
  - `notify.go` 用 `gen2brain/beeep` 为每个新的阻塞请求发桌面通知：异步发送，失败只写日志，设置 `PAIR_NO_NOTIFY` 时不发。
- **`internal/output`（新）**：面向模型的文本渲染，CLI 与 MCP 共用。原 `internal/cli/text.go` 已删除。
- **`internal/cli`**：
  - 新增 `review`、`wait`、`mcp` 命令。
  - `ask` 改为读带 Frontmatter 的决策卡片。
  - `init` 删除 `--git-hooks`，改为输出轻迁移指引。
  - 删除 `git-hook`、`bind`、`session` 等命令，以及 `before-tool` 以外的 Hook 事件。
- **`internal/client`**：新增 `DialAny`。它连接任意版本的常驻进程，不按构建指纹请求其退出，供 `pair mcp` 使用；`Dial` 行为不变。
- **`internal/mcp`（新）**：基于 `modelcontextprotocol/go-sdk` 的 stdio Server，工具为 `status`、`list`、`show`、`lookup`、`update`、`ask`、`review`。
  - 文本内容与等价 CLI 输出一致，`structuredContent` 为响应 JSON。
  - ask / review 先创建请求再以 `cancel_on_disconnect` 等待；收到 `Unavailable` 时重新连接（必要时拉起常驻进程），续等同一请求。
  - 请求带进度令牌时每 15 秒发一次进度通知。
  - 会话 ID 取 `CLAUDE_CODE_SESSION_ID`，没有时取 `mcp-<pid>`；宿主名取 `initialize` 中的 `clientInfo.name`。

## 宿主实测结论

用真实 `claude -p` 挂载记录全部消息的探针 stdio 服务（Claude Code 2.1.334），已写入 plan 4.11：

- `tools/call` 的 `_meta` 总带 `progressToken`。
- 默认不自动转后台。设置 `CLAUDE_AUTO_BACKGROUND_TASKS=1` 后超过 120 秒才转后台，调用本身继续运行；`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0` 关闭转后台。
- 空闲超时时宿主放弃调用，不发 `notifications/cancelled`；进度通知会重置空闲计时。
- 中断 `claude -p` 时同样不发取消，宿主直接结束服务进程。

据此确定的实现：

- 心跳：等待期间定期发送进度通知。
- 取消：以连接断开表达，`notifications/cancelled` 与进程退出都会让 `Wait` 连接断开。
- 常驻进程重启：不算取消，重新连接后续等。
- 转后台：不做处理。

## Prompt 未写明、自行补齐的细节

- `show` 的区块状态标注放在原文之后、整文件 base 之后，原文可直接作为 `update` 的底稿（plan 4.2 已同步）。
- `review` 未给标题时，默认标题为「过目 <targets>」。
- 工作台 `Edit` 把内容有变化的区块直接写入新的 `confirmed_hash`（人改即确认）；`--baseline` 只确认本次新增的区块。
- CLI 的 `ask`、`review`、`wait` 未传 `--timeout` 时，单次等待秒数取 `config.toml` 的 `ask_wait_timeout_secs`。
- 环境变量 `PAIR_NO_NOTIFY` 关闭桌面通知，测试中设置（plan 4.1 已同步）。
- MCP `list` 的 `kind` 取 `module|flow`，与 MCP `update` 的 `kind` 一致；CLI 位置参数仍为 `modules|flows`。
- 常驻进程报「接口不存在」时，MCP 工具的修复操作为「重启宿主会话；仍失败时执行 `pair serve --stop`」。`pair mcp` 比常驻进程新时，只重启会话无效（plan 4.1 已同步）。

## 测试与验证

- `go test ./...`、`go test -race ./internal/...`、golangci-lint v2.15.0（0 问题）均通过，deadcode 无输出。
- 单元测试：
  - `internal/store`：新增 `TestRequests`、`TestMigrateFromV2`。
  - `internal/core`：新增 `TestAskParallelSessions`、`TestAskValidation`、`TestWaitTimeoutAndCancel`、`TestReview`、`TestUpdateBaseline`、`TestEdit`。
  - `internal/output`：新增渲染测试。
- 端到端用例：
  - 删除：`ask_wait`、`bind`、`branch_stage`、`commit_hook`、`decision_close`、`hook_stop`、`session_identity`、`skip_trailer`。
  - 重写：`check`（含 `--diff`）、`confirm`、`hook_fail`、`hook_tool`、`init`、`merge_driver`、`update_control`、`update_guard`、`update_base`、`watch`。
  - 新增：
    - `ask_parallel`：多会话并行 ask。
    - `review_edit`：review 加工作台 Edit 差异。
    - `baseline`：`--baseline` 写入。
    - `wait_resume`：等待超时后续等。
    - `mcp`：真实 `pair mcp` 子进程，覆盖工具列表、读写与 CLI 输出一致、阻塞 ask、取消调用与结束进程后请求取消、常驻进程重启后续等。
    - `mcp_fingerprint`：版本不同的 `pair mcp` 不重启常驻进程。
  - 用例中的工作台操作以持 Cookie 的 Connect 请求模拟。
  - 测试程序 `mcpcall` 注册在 `cmd/pair/script_test.go`，经真实 stdio 连接调用一次工具。

尚未自动化覆盖：

- 15 秒心跳只手动验证过一次：33 秒内收到 2 次进度通知，超时断开后请求变为已取消。
- `mcp` 用例的 SIGINT 场景中，客户端随后关闭会话，没有单独隔离 `notifications/cancelled` 路径。Windows 上该段改用 KILL，`mcp_fingerprint` 在 Windows 上跳过。
- 真实 `claude -p` 会话中的 MCP 阻塞调用，留到阶段 4 验收。

## 留给后续阶段

- **阶段 3**：`web/src/gen` 已按新契约重新生成，`web/src/` 业务代码仍是旧实现，`pnpm -C web lint` / 类型检查在阶段 3 改完前不通过。
- **阶段 4**：以下文件仍是旧版，需按 plan 第 5 节改写：
  - `plugin/claude-code/hooks/hooks.json`：仍注册已删除的 `session-start`、`prompt-submit`、`after-tool`、`before-stop`、`session-end`，在宿主中会报错。
  - 新增 `plugin/claude-code/.mcp.json`。
  - `plugin/claude-code/skills/pair/SKILL.md`、`scripts/accept-claude.sh`、README.md、AGENTS.md。
