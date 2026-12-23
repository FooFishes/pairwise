---
id: commands
group: Agent 与命令行
scope:
  - "internal/cli/**"
  - "internal/output/**"
  - "internal/core/export.go"
  - "cmd/pair/main.go"
---

# 命令行

`pair` 的命令供开发者与 Agent 在终端中使用。命令的输出写给 Agent 阅读，Agent 照着输出里的「下一步」或「修复操作」继续执行。

## 命令总览 {#overview}

`pair` 的命令按用途分组。除 `serve` 与 `project` 外，命令都作用于当前目录所在的项目。

| 用途 | 命令 |
|---|---|
| 初始化与校验 | `init`、`check [--strict] [--diff [<base-ref>]]` |
| 读取 | `status`、`list [modules\|flows]`、`show <id[#sec]>`、`lookup <path...>`、`export [<id>...]` |
| 写入 | `update <id[#sec]>`、`delete <id>...`、`confirm <id[#sec]>` |
| 等待开发者回应 | `ask`、`review <id[#sec]>...`、`wait <请求编号>` |
| 常驻进程与项目 | `serve [--open] [--stop]`、`project add\|remove\|list`、`watch --jsonl` |
| 宿主接入 | `mcp`、`hook before-tool` |
| Git 合并 | `merge-driver` |

- `init`、`check` 与 `merge-driver` 不启动常驻进程，可以在 CI 与 Git 合并中执行。
- 当前目录不在已初始化的工作树中时，项目内的命令报错，不启动常驻进程。
- 项目内的命令自动登记当前项目，开发者不需要先执行 `pair project add`。
- 全局参数 `--session` 标出发起请求与写入文档的会话，默认读取环境变量 `PAIR_SESSION_ID`。
- 全局参数 `--json` 让命令输出结构化的结果。

## 输出与退出码 {#output}

命令默认输出给 Agent 阅读的文字。命令行与 MCP 工具对同一个操作输出相同的文字。

| 退出码 | 情形 |
|---|---|
| `0` | 成功；`ask`、`review`、`wait` 等待超时、请求被跳过或被取消 |
| `1` | 操作失败；`check` 发现错误 |
| `2` | 用法错误：参数不对、输入为空，或输入的内容不符合要求 |

- 命令成功时，输出末尾附「下一步」。
- 命令失败时，输出附可直接执行的「修复操作」。
- 命令失败时，输出只有错误说明与修复操作，不带错误码。
- 用法错误的输出有三行：「用法错误：原因」、「用法：命令行」与「执行 `pair <命令> --help` 查看完整说明」。
  - 参数解析的英文报错都改写为中文。
- `init` 只输出文字与迁移指引，不支持 `--json`。

## 正文的输入 {#input}

`update` 与 `ask` 的正文来自 `--file` 指定的文件，没有 `--file` 时来自标准输入。

- 标准输入是终端、输入为空或只有空白时，命令报用法错误。
  - 这条规则防止漏写 heredoc 或生成了空文件时清空文档。
- `--file` 读取失败时，命令报用法错误，并提示相对路径按当前目录解析。
- `update --kind` 只接受 `module` 或 `flow`。

## 读取文档 {#read}

读取类的命令只输出内容，不改动任何文件。

| 命令 | 输出 |
|---|---|
| `status` | 当前项目的分支、文档数、待核对计数与等待中的请求 |
| `list [modules\|flows]` | 模块与流程文档的列表与各自的待核对计数 |
| `show <id[#sec]>` | 文档或区块的原文，原文之后逐个区块标注状态，末尾是基准哈希 |
| `show <id#sec> --sketch` | 这个区块与区块中各小节的草图源码 |
| `show <id> --overview` | 总览草图的源码 |
| `lookup <path...>` | 源码路径所属的模块文档 |
| `export [<id>...] [--out <dir>]` | 适合在 GitHub 或普通编辑器中阅读的 Markdown，不含草图 |

- `show` 的原文中只有草图的引用，不含草图的源码。
- `show` 在区块的状态之后逐条列出这个区块最外层的待核对条目，每条只列首行。
- `show` 对待核对区块与待核对条目都附同一句提示：「待核对：非强制规则，与实测结果或新需求冲突时可修订，必要时发起 ask 决策」。
- `status` 与 `list` 分别列出待核对区块数与待核对条目数，数量为零的不列出。
- `lookup` 的参数是目录时，`lookup` 按目录中的文件查找。
  - 被 `.gitignore` 或 `ignore_globs` 忽略的文件不参与查找。
- `export` 的结果只供阅读，不提交进仓库。

## 写入与确认 {#write}

Agent 用 `update` 写入文档，开发者用 `confirm` 确认区块。区块状态的变化见 @format#status，两侧改动的合并见 @conflicts#update。

| 目标 | 输入 | 结果 |
|---|---|---|
| 已有的 `id#sec` | 一个区块 | 只替换这个区块 |
| 新的 `id#sec` | 一个区块 | 在文档末尾追加这个区块 |
| `id` | 含 Frontmatter 的完整文档 | 替换整篇文档，文档不存在时新建 |

- 更新已有文档时，`update` 要求 `--base` 给出 `pair show` 输出的基准哈希。
  - 漏传 `--base` 时，`update` 拒绝写入并给出修复命令。
- 新建文档时，`update` 不需要 `--base`，`--kind` 决定文档放进 `modules/` 还是 `flows/`。
- 区块输入的首行是 `## 标题 {#sec}` 时，`update` 替换整个区块，包括标题。
- 区块输入的首行不是标题时，`update` 保留原标题，只替换正文。
- 区块输入以 Frontmatter 开头时，`update` 拒绝写入。
- 区块输入吞掉或夹带其他区块时，`update` 拒绝写入。
- `update --sketch <文件>` 写入区块的草图，`update <id> --sketch <区块 ID>=<文件>` 写入整篇文档中某个区块的草图，`--overview <文件>` 写入总览草图。
  - 只交回草图时，`update` 可以不带文字输入。
  - 交回的单元去掉草图引用时，`update` 删除对应的草图文件。
- `update` 成功后输出新的基准哈希。连续更新同一篇文档时，Agent 使用新的基准哈希。
- `update --baseline` 把本次新增的区块记为已确认，用于首次从已有代码整理文档。
- `confirm <id#sec>` 确认一个区块并清空区块的待核对条目；省略 `#sec` 时，`confirm` 确认全部区块。
- `confirm` 的输出说明区块已确认、待核对条目已清空，并附新的基准哈希。

## 删除文档 {#delete}

Agent 用 `delete` 删除整篇不再需要的文档，文档的全部草图一起删除。一条命令可以删除多篇文档。

| 情况 | 结果 |
|---|---|
| 每篇文档的 `--base` 都与当前内容一致，并且没有下面几种情况 | 删除这些文档与它们的全部草图 |
| 某篇文档在读取之后被改过 | 一篇也不删，提示重新执行 `pair show` |
| 等待中的决策或审阅涉及这些文档 | 一篇也不删，列出这些请求 |
| 这条命令之外的文档还引用这些文档 | 一篇也不删，列出引用所在的文件与行 |
| 开发者对这些文档有没送出的意见 | 照常删除，意见保留在意见页 |

- `pair delete <id>... --base <hash>...` 为每篇文档带一个基准哈希，`--base` 按文档的顺序重复。
- `--base` 的个数与文档的个数不一致时，`delete` 报用法错误。
- 互相引用的文档写进同一条 `delete` 一起删除。
- 删除成功后，输出列出删除的文档与草图文件，以及每篇文档没送出的意见数。
- 删除出现在工作台的改动页，见 @wb-nav#changes。

## 初始化 {#init}

`pair init` 在仓库中建立 `.pair/` 并注册合并驱动，可以重复执行。

1. 创建 `.pair/modules/` 与 `.pair/flows/`。
2. 写入默认的 `.pair/config.toml`。
3. 在 `.pair/.gitattributes` 中写入文档与草图的合并规则。
4. 在仓库的 Git 配置中注册文档与草图的合并驱动。
5. 输出迁移指引：先建骨架，按模块逐步补齐，首次整理出的区块以 `--baseline` 写入，最后执行 `pair check` 与 `pair lookup` 校验。

- `config.toml` 已存在时，`pair init` 保留原文件，并提示「已保留现有」。
- `.gitattributes` 中已有的规则不重复写入。
- 已初始化的仓库重新执行 `pair init` 时，`pair init` 补齐新增的合并驱动配置。

## 校验 {#check}

`pair check` 检查 `.pair/` 中全部文档的写法与引用，检查项见 @format#check。

- `pair check` 发现错误时，以退出码 `1` 结束。
- `--strict` 把警告也当作错误。
- `--diff` 检查改动的源码对应的模块文档是否一起更新。
  - 不带参数时，`--diff` 检查暂存区。
  - 带 `<base-ref>` 时，`--diff` 检查 `<base-ref>...HEAD`。
  - `<base-ref>` 只能与 `--diff` 一起使用。
- 源码改动了而对应的模块文档没有更新时，`pair check --diff` 报错，列出改动的文件与修复命令。
  - 修复命令是 `pair show` 核对后用 `pair update <id>#<sec> --base <hash>` 同步，并与源码一起提交。
  - 被 `ignore_globs` 忽略的源码不参与检查。
- 比较 `<base-ref>` 失败时，`pair check` 提示用 `git rev-parse --verify` 确认引用，并提示在 CI 的浅克隆中先 `git fetch` 目标分支。

## 等待开发者回应 {#wait}

`ask` 与 `review` 发起请求后等待开发者回应，`wait` 继续等待已有的请求。三个命令的等待方式相同。

| 等待的结果 | 命令输出 | 退出码 |
|---|---|---|
| 开发者回应了决策 | 所选方案与备注，或自定义回复 | `0` |
| 开发者提交了审阅 | 逐个区块的结论、意见、改动差异与新的基准哈希 | `0` |
| 开发者跳过了决策 | 默认方案，或「暂不决定」 | `0` |
| 请求被取消 | 「已取消」 | `0` |
| 等待超时 | 「仍在等待开发者回应」与 `pair wait <请求编号>` | `0` |

- 单次等待的秒数取 `--timeout`；没有 `--timeout` 时，取 `.pair/config.toml` 中的 `ask_wait_timeout_secs`，默认 {90} 秒。
- 等待超时或中断等待时，请求保持等待，`pair wait <请求编号>` 继续等待。
- 开发者在两次等待之间回应时，下一次 `pair wait` 立即输出结果。
- 命令行发起的请求，宿主记为 `cli`，并记下当前目录。
- `ask` 的输入是带 Frontmatter 的 Markdown：Frontmatter 写 `title`、`targets`、`default_option` 与 `multiple`，其余部分是决策卡片的正文。
  - `targets` 是不带 `@` 的 `module#sec` 列表。
  - `multiple` 为 `true` 时，开发者可以选择多个方案。
- 决策卡片不符合以下要求时，`ask` 不发起请求，以退出码 `2` 结束：
  - `title` 不为空；
  - 正文包含 `compare` 块；
  - 正文中的引用都存在；
  - `targets` 中的区块都存在；
  - `default_option` 是 `compare` 块中的方案。
- `review` 至少需要一个目标，可以附 `--title` 与 `--message`。

## 常驻进程与项目 {#serve}

`serve` 与 `project` 管理常驻进程与项目的登记，可以在任意目录执行。

| 命令 | 作用 |
|---|---|
| `pair serve` | 确保常驻进程运行，输出进程号、版本与带一次性令牌的工作台地址 |
| `pair serve --open` | 同上，并在默认浏览器中打开工作台 |
| `pair serve --stop` | 停止常驻进程，全部项目随之关闭 |
| `pair project add [<dir>]` | 登记目录所在的工作树，默认是当前目录 |
| `pair project remove [<dir>\|<id>]` | 取消登记，默认是当前目录所在的项目 |
| `pair project list` | 每行列出项目 ID、名称与路径 |

- 开发者在已初始化的工作树中执行 `pair serve` 时，`pair serve` 同时登记这个项目，输出项目名与路径，工作台地址指向这个项目。
- 浏览器打开失败时，`pair serve --open` 提示开发者手动打开地址。
- `--open` 与 `--stop` 不能同时使用。
- `pair serve --stop` 分别报告「已停止常驻进程」或「常驻进程未运行」。
- 工作树已被删除的项目，开发者可以按项目 ID 移除。
- 项目还有等待回应的请求时，`pair project remove` 被拒绝。
- `pair project list` 对无法打开的项目另起一行说明原因。

## 事件流 {#watch}

`pair watch --jsonl` 每行输出当前项目的一个 JSON 事件，开发者可以观察项目的实时变化。

| 事件 | 发生的时机 |
|---|---|
| `doc_changed` | 文档或草图被写入，或在磁盘上被改动 |
| `branch_changed` | 工作树切换了分支 |
| `request_changed` | 请求被发起、回应或取消 |
| `note_changed` | 意见被写入、改写、删除或送出 |

- `--jsonl` 必须写明。
- 没有 `--since` 时，`pair watch` 只输出命令开始之后的新事件。
- 连接断开时，`pair watch` 自动重连，并补上断开期间的事件。
