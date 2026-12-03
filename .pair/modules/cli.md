---
id: cli
scope:
  - "internal/cli/**"
  - "cmd/pair/main.go"
sections:
  commands:
    confirmed_hash: "1cbb2984759a"
    pending: ["9ad265b06467", "9b444c93efc3", "23e46e7bede7"]
  output:
    confirmed_hash: "a1269292f2ef"
  input:
    confirmed_hash: "78b070487389"
  init:
    confirmed_hash: "a6ea7b919abd"
  check:
    confirmed_hash: "cce1e6d8fdf8"
  merge-driver:
    confirmed_hash: "be0b144211a8"
  wait:
    confirmed_hash: "727ebc932ef4"
  serve:
    confirmed_hash: "1ac7958033ca"
    pending: ["d5968dd6bffe", "c7cbc817332d", "eea9c2b9aa3c", "d1fc6b11d4f5", "030089732e43", "3cee2fdc180a"]
  hook:
    confirmed_hash: "ea1bb83cd61c"
---

# 命令行

`pair` 的 cobra 命令。`init`、`check`、`merge-driver` 在进程内直接执行，其余命令一律经用户级常驻进程完成；默认输出面向模型阅读的文本，`--json` 输出结构化结果。

## 命令总览 <!-- #commands -->

命令按执行位置分为三类。进程内命令服务于 CI 与 `git merge`，这些场景不应拉起后台进程；其余命令经 `client` 模块连接用户级常驻进程，未运行时自动拉起。项目内的命令先在本地确认当前目录位于已初始化的工作树中（未初始化时直接报错，不拉起常驻进程），再把该工作树登记为项目，带上项目 ID 调用；`serve` 与 `project` 不要求身处项目中。

```mermaid
flowchart LR
  A["pair 命令"] --> B{"执行位置"}
  B -->|"进程内"| L["init · check · merge-driver"]
  B -->|"经常驻进程（当前项目）"| R["status · list · show · lookup<br/>update · confirm · ask · review · wait · watch"]
  B -->|"经常驻进程（与项目无关）"| G["serve · project"]
  B -->|"宿主接入"| H["mcp · hook before-tool"]
  R --> D[("常驻进程")]
  G --> D
  H --> D
  X["daemon（隐藏）"] -.->|"前台运行"| D
```

| 类别 | 命令 | 说明 |
|---|---|---|
| 进程内 | `init` | 初始化 `.pair/` 并注册合并驱动 |
| 进程内 | `check [--strict] [--diff [<base-ref>]]` | 校验文档，`--diff` 供 CI 使用 |
| 进程内 | `merge-driver [--virtual --marker-size <n>] <base> <ours> <theirs>` | Git 合并驱动 |
| 读 | `status`、`list [modules\|flows]`、`show <id[#sec]>`、`lookup <path...>` | 概况、列表、原文与源码反查 |
| 写 | `update <id[#sec]>`、`confirm <id[#sec]>` | 三路合并更新、确认区块并清空待核对条目 |
| 阻塞请求 | `ask`、`review <id[#sec]>...`、`wait <request-id>` | 发起决策与审阅并等待回应 |
| 进程管理 | `serve [--open] [--stop]`、`watch --jsonl [--since <seq>]` | 工作台地址、停止进程、当前项目的事件流 |
| 项目管理 | `project add [<dir>]`、`project remove [<dir>\|<id>]`、`project list` | 登记、取消登记与列出项目 |
| 宿主接入 | `mcp`、`hook before-tool` | stdio MCP 服务与 `PreToolUse` Hook |

- `cmd/pair` 只调用 `cli.Execute`，并注入 `core.New` 供隐藏命令 `pair daemon` 启动常驻进程，`cli` 本身不依赖 `core`。
- 全局参数只有 `--json` 与 `--session`，后者默认读取环境变量 `PAIR_SESSION_ID`，仅作为 `ask` 与 `review` 请求上的会话标签。

## 输出与退出码 <!-- #output -->

- 默认输出面向模型的文本，由 `output` 模块渲染，与 MCP 工具结果措辞一致；成功附带「下一步」，失败附带可直接执行的「修复操作」。
- `--json` 输出响应的 protojson，经 `encoding/json` 规整后再输出，保证空白稳定。`init` 只输出文本与迁移指引，不支持 `--json`。
- 常驻进程返回的业务错误只输出其 Message，不带错误码前缀。

| 退出码 | 情形 |
|---|---|
| `0` | 成功；`ask`、`review`、`wait` 等待超时、请求被跳过或被取消 |
| `1` | 业务错误、`check` 存在错误级诊断 |
| `2` | 用法错误：参数解析失败、执行阶段发现的用法错误、常驻进程返回 `InvalidArgument` |

- CLI 侧的用法错误（参数解析与执行阶段）统一输出「用法错误：原因」「用法：命令行」与「执行 `pair <命令> --help` 查看完整说明」三行，其中 cobra 的英文报错改写为中文。

## 输入读取 <!-- #input -->

`update` 与 `ask` 的正文优先读取 `--file`，未指定时读取 stdin。

- stdin 是终端、输入为空或只有空白时一律按用法错误处理，避免遗漏 heredoc 或生成空文件时清空文档内容。
- `--file` 读取失败时报用法错误，并提示相对路径按当前目录解析。
- `update --kind` 只接受 `module` 或 `flow`。

## 初始化 <!-- #init -->

`pair init` 可重复执行，每一步都是幂等的；已初始化的仓库重新执行即可补齐新增的合并驱动配置。

1. 创建 `.pair/modules/` 与 `.pair/flows/`。
2. `config.toml` 不存在时写入默认配置，已存在时保留并提示「已保留现有」。
3. 确保 `.pair/.gitattributes` 含 `*.md merge=pair` 一行，不重复追加。
4. 在仓库 Git 配置中注册 `merge.pair`（`pair merge-driver %O %A %B`）与交叉合并用的 `merge.pair-virtual`（`--virtual --marker-size %L`），并将后者设为 `merge.pair.recursive`。
5. 输出轻迁移指引：先建骨架、按模块渐进补齐、首次抽出的区块以 `--baseline` 入库、最后执行 `pair check` 与 `pair lookup` 校验。

## 校验 <!-- #check -->

`pair check` 在进程内加载 `.pair/` 并调用 `check` 模块，存在错误级诊断时以退出码 `1` 结束。

- `--strict` 将警告视为错误。
- `--diff` 不带参数时检查暂存区，带 `<base-ref>` 时检查 `<base-ref>...HEAD`；`<base-ref>` 只能与 `--diff` 一起使用。
- 比较 `<base-ref>` 失败时提示用 `git rev-parse --verify` 确认引用，并在 CI 浅克隆环境中先 `git fetch` 目标分支。
- 漏更新的模块报为 `doc-not-updated` 错误，列出改动文件，修复操作是 `pair show` 核对后以 `pair update <id>#<sec> --base <hash>` 同步并与源码一并提交。

## 合并驱动 <!-- #merge-driver -->

`pair merge-driver` 由 Git 在 merge 或 rebase 时调用，结果写回 `<ours>`。结构化合并本身由 `merge` 模块完成，命令只负责回退与退出判定。

```mermaid
flowchart TD
  S["读取 base / ours / theirs"] --> P{"均可解析？"}
  P -->|"是"| M["按结构三路合并"]
  P -->|"否"| V1{"--virtual？"}
  M --> C{"有冲突？"}
  C -->|"无"| OK["写回 ours，退出 0"]
  C -->|"仅区块顺序"| V3{"--virtual？"}
  V3 -->|"否"| ORD["按 ours 顺序写回<br/>输出两侧顺序，退出 1"]
  V3 -->|"是"| ORDV["按 base 顺序写回，退出 0"]
  C -->|"有"| V2{"--virtual？"}
  V2 -->|"否"| MK["写入冲突标记<br/>输出修复操作，退出 1"]
  V2 -->|"是"| LINE0["git merge-file 按行合并<br/>标记长度取 %L，退出 0"]
  V1 -->|"是"| LINE0
  V1 -->|"否"| LINE1["git merge-file 按行合并<br/>按结果分情形提示，退出 1"]
```

- 双方各自新建、没有共同祖先时 base 为空文件，照常按结构合并。
- 合并基或 `--virtual` 模式下的任一输入带任意长度的冲突标记时视为无法解析。
- `--virtual` 模式下仅有区块顺序冲突时不按行合并，避免移动过的区块被复制一份。
- 回退按行合并后再次解析结果，按「仍无法解析」「无标记但无法解析」「标记位于围栏代码块内」「无标记」四种情形给出不同修复操作。
- 修复操作从 ours、theirs、base 中第一个带 `id` 的 Frontmatter 取文档 ID，引导 `pair show` 查看后以 `pair update <id> --base <hash>` 整文档覆盖，再 `git add`；明确禁止用 `git checkout --ours/--theirs` 丢弃另一侧。

## 阻塞等待 <!-- #wait -->

`ask` 与 `review` 创建请求后立即进入等待，`wait` 对已有请求续等，三者共用同一段等待逻辑。

```mermaid
sequenceDiagram
  participant A as Agent
  participant C as pair CLI
  participant D as 常驻进程
  participant U as 工作台
  A->>C: pair ask / review
  C->>D: Ask / Review（会话标签）
  D-->>C: 请求 ID r-n
  C->>D: Wait(r-n, timeout)
  alt 超时
    D-->>C: 仍在等待
    C-->>A: 退出 0，下一步 pair wait r-n
  else 开发者回应
    U->>D: Respond
    D-->>C: 结果
    C-->>A: 结论或意见与差异，退出 0
  end
```

- 单次等待秒数取 `--timeout`，未指定或不大于 `0` 时取 `config.toml` 中的 `ask_wait_timeout_secs`。
- 超时、跳过与取消都不是错误，退出码为 `0`；中断等待不取消请求，可再执行 `pair wait <request-id>` 续等。
- 会话标签为 `--session`（默认 `PAIR_SESSION_ID`），宿主名记为 `cli`，并附当前目录。
- `ask` 的输入是带 Frontmatter 的 Markdown：CLI 从 Frontmatter 读取 `title`、`targets`（不带 `@` 的 `module#sec` 列表）与 `default_option`，其余部分作为卡片正文。
- 卡片由常驻进程校验，未通过时不创建请求、以退出码 `2` 结束：`title` 必填，正文必须含 `pw:compare` 方案容器，非空的 `targets` 必须可解析，非空的 `default_option` 必须是其中的方案。
- `review` 至少需要一个目标，可附 `--title` 与 `--message`。

## 常驻进程管理 <!-- #serve -->

- `pair serve` 可在任意目录执行：确保常驻进程运行，输出 PID、版本与带一次性 `?token=` 的工作台地址；在已初始化的工作树中执行时顺带登记该项目，另输出项目名与路径，地址指向该项目（`#/p/<项目 ID>`）。`--open` 另在默认浏览器中打开，失败时提示手动打开。
- `pair serve --stop` 停止常驻进程，全部项目随之关闭，分别报告「已停止常驻进程」或「常驻进程未运行」；`--open` 与 `--stop` 互斥。
- `pair project add [<dir>]` 登记目录所在的工作树，默认当前目录；项目内的其他命令也会自动登记，无需事先执行。
- `pair project remove [<dir>|<id>]` 取消登记，默认当前目录所在的项目；工作树已被删除的项目可按项目 ID 移除。不改动工作树中的任何文件，项目仍有等待回应的请求时被拒绝。
- `pair project list` 每行列出项目 ID、名称与路径，无法打开的项目另起一行说明原因。
- `pair watch --jsonl` 每行输出当前项目的一个 JSON 事件，`--jsonl` 必填；未指定 `--since` 时从项目当前的最新序号开始，只输出此后的新事件，断线时凭最后收到的序号重连补发。

## 宿主 Hook <!-- #hook -->

`pair hook before-tool` 供宿主 `PreToolUse` Hook 调用，从 stdin 读取宿主 JSON，转交常驻进程判定后原样输出其回应。

- 关闭 cobra 参数解析，参数在执行阶段自行校验；任何失败都只以退出码 `1` 结束，因为退出码 `2` 在宿主中表示拦截，拦截只经 JSON 输出表达。
- 优先按宿主 JSON 中的 `cwd` 定位工作树，无法解析时退回当前目录；不在 Git 仓库中或工作树未初始化 `.pair/` 时静默放行。
