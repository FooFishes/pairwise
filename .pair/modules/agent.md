---
id: agent
group: Agent 与命令行
scope:
  - "internal/mcp/**"
  - "internal/hook/**"
  - "internal/core/hook.go"
  - "internal/core/requests.go"
  - "internal/core/requests_test.go"
  - "plugin/**"
  - ".claude-plugin/**"
  - "scripts/**"
---

# Agent 接入

Agent 经 Claude Code 插件使用 Pairwise。插件让 Agent 调用 `pair` 的 MCP 工具，阻止 Agent 用编辑工具直接改 `.pair/`，并用 `SKILL.md` 规定 Agent 怎样读写文档。

## 插件 {#plugin}

开发者安装插件后，Agent 在会话中就能读写文档、发起决策与审阅。

| 插件的部分 | 作用 |
|---|---|
| MCP 服务 `pair` | 宿主启动 `pair mcp`，Agent 调用 `pair mcp` 提供的工具 |
| `PreToolUse` Hook | 宿主在 Agent 调用编辑工具前执行 `pair hook before-tool`，见 @agent#guard |
| `SKILL.md` | 规定 Agent 怎样读写文档、怎样写规则、何时发起决策与审阅 |

- `SKILL.md` 要求一篇文档对应开发者能感知的一件事，不按代码的包划分。
- `SKILL.md` 要求 Agent 把开发者提出的要求写成上一级规则，把 Agent 自行补全的细节写成下一级条目。
- `SKILL.md` 规定每个区块自上而下依次是说明、视图、规则、例外，写法见 @format#unit。
- `SKILL.md` 规定写作的句式：主语写明，条件只用「…时，…」，不用比喻与自造词，不写函数名、接口名与错误码。
- `SKILL.md` 附带反例、正例与区块重写的样例。
- 验收脚本 `scripts/accept-claude.sh` 用真实的 Claude Code 会话验收插件。
  - 验收脚本在独立的数据目录与随机端口下运行，日常使用的常驻进程不受影响。

## MCP 工具 {#tools}

MCP 工具作用于 `pair mcp` 启动目录所在的项目。每个工具输出与同名命令相同的文字。

| MCP 工具 | 对应的命令 |
|---|---|
| `status`、`list`、`show`、`lookup` | 同名的读取命令 |
| `update` | `pair update`；`sketch`、`sketches` 与 `overview` 参数对应 `--sketch` 与 `--overview` |
| `delete` | `pair delete`；`docs` 参数中每篇文档带 `id` 与 `base` |
| `ask` | `pair ask`，开发者回应后返回 |
| `review` | `pair review`，开发者回应后返回 |

- MCP 工具只返回文字。
- Agent 的会话 ID 取环境变量 `CLAUDE_CODE_SESSION_ID`；环境变量没有设置时，会话 ID 是 `mcp-<进程号>`。
- 开发者重新编译 `pair` 后，`pair mcp` 不重启常驻进程。
  - 开发者需要让 Agent 用上新版本时，先执行 `pair serve --stop`，再重启宿主会话。
- `pair mcp` 的版本旧于常驻进程、调用失败时，修复操作是重启宿主会话。

## 等待开发者回应 {#wait}

Agent 调用 `ask` 或 `review` 后，会话停下等待，直到开发者在工作台回应。

- 等待期间，`pair mcp` 每 {15} 秒向宿主报告一次进度，宿主不会因为长时间没有输出而中断调用。
- 开发者在宿主中中断调用，或宿主结束会话时，请求变为已取消。
- 宿主既没有取消调用也没有结束会话时，请求保持等待，开发者可以在工作台取消请求。
- 常驻进程重启时，Agent 继续等待同一个请求。
- 宿主把调用转入后台时，开发者的回应仍送回原来的会话。
- 两个会话同时等待时，开发者回应一个会话的请求，另一个会话继续等待。

## 决策的去向 {#ask-outcome}

Agent 发起决策后停下等待。开发者的回应决定 Agent 接下来做什么。

```sketch 决策的五条去向
```

- (1) 开发者选择方案时，Agent 按所选方案执行。
  - 开发者附带备注时，Agent 同时按备注执行。
  - 决策允许多选时，开发者可以选择多个方案，Agent 都执行。
- (2) 开发者发送自定义回复时，Agent 按回复的内容执行。
- (3) 开发者选择「使用默认方案」时，Agent 按决策中标明的默认方案执行。
- (4) 开发者选择「暂不决定」时，Agent 搁置这个取舍，继续做与这个取舍无关的工作。
- (5) 开发者取消请求时，Agent 如实告知没有得到结论，不自行假定结论。
- 结论涉及文档变更时，Agent 调用 `update` 同步受影响的区块。

## 审阅的结果 {#review-outcome}

Agent 发起审阅后停下等待。开发者提交审阅后，Agent 逐个区块拿到结论。

| 区块的结论 | 条件 |
|---|---|
| 已附意见 | 开发者对区块写了意见；区块的内容也有变化时，结果附带差异 |
| 已编辑 | 区块的内容相对审阅开始时有变化，结果附带差异 |
| 仍待核对 | 提交时区块待核对或带待核对条目 |
| 已确认 | 审阅开始时区块待核对或带待核对条目，提交时区块已确认且没有待核对条目 |
| 未改动 | 其余情况 |

- 一个区块符合多个条件时，结论取表格中靠前的一行。
- 结果同时带回开发者的总体意见、意见列表与各篇文档最新的基准哈希。
  - 每条意见带位置、开发者写意见时的原文与意见。
- 结果中有意见时，Agent 按意见修改，并用结果中最新的基准哈希调用 `update`。
- 开发者编辑过的内容已是最新，Agent 不改回去。

## 写保护 {#guard}

Agent 改 `.pair/` 中的文档只能经 `update`，删除文档只能经 `delete`。插件在 Agent 调用编辑工具前检查目标路径。

| 情形 | 结果 |
|---|---|
| Agent 用 Edit、Write、MultiEdit 或 NotebookEdit 写 `.pair/` 中的文件 | 宿主拒绝这次调用，拒绝原因给出 MCP `update` 工具与等价的 `pair update` 命令 |
| Agent 用编辑工具写 `.pair/` 之外的文件 | 宿主按自己的权限设置处理 |
| 宿主的工作目录不在已初始化 `.pair/` 的工作树中 | 宿主按自己的权限设置处理 |

- `pair hook before-tool` 按宿主给出的工作目录查找工作树；宿主给出的工作目录无效时，按当前目录查找。
- `pair hook before-tool` 自身出错时，以退出码 `1` 结束，宿主显示错误，不拒绝这次调用。
