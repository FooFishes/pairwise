# DX 重构阶段 4：宿主接入、文档同步与终验交接

本阶段收尾 DX 重构：修补工作台编辑的确认边界，把 Claude Code 插件改为以 MCP 工具为主入口，同步 README、AGENTS 与 plan，清除全仓旧版概念，并用真实的 `claude -p` 会话跑通终验。终验中发现并修复了两个缺陷：MCP 结果被宿主替换成 JSON，以及停止常驻进程时的误判。

## 提交

- `a956854 fix(core)`：工作台编辑的目标区块与只改假设的区块一并确认。
- `dfc6979 docs(plan)`：同步工作台现行形态，移除阶段过渡说明。
- `2cc0eec feat(plugin)`：以 MCP 工具为主入口，Hook 精简为 `.pair/` 写保护。
- `9422339 test`：移除测试中残留的旧版概念。
- `560d7f7 docs`：README 与 AGENTS 同步 MCP 架构，清除旧版概念。
- `b01a1d0 fix(mcp)`：工具结果只返回文本，不附 `structuredContent`。
- `a6fe4ad fix(client)`：按旧实例 pid 判断常驻进程已停止。
- `83910ee test(scripts)`：重写 `scripts/accept-claude.sh`，AGENTS 的依赖说明随之更新。
- `7898422 chore`：`gitx`、`client` 的注释与 `init.txtar` 的说明去掉旧版钩子措辞。
- `7a7245e docs(plugin)`：SKILL 写明「下一步」中的 `pair <命令>` 对应同名 MCP 工具，并修正 `review` 差异的说明。
- `6775870 docs(plan)`：4.1 写明 `pair serve --stop` 的判定。
- `docs(handoff)`：本文件。

## 一、修补与文档同步

- **「保存并确认」的确认边界**（`internal/core/update.go`）：
  - `modeEdit` 下，以下区块都写入新的 `confirmed_hash` 并缓存确认原文：
    - 编辑的目标区块（`id#sec`），即使正文未变；
    - 正文有变化的区块；
    - `assumptions` 与写入前不同的区块。
  - 修复前，只改假设或原样保存都不会确认，界面按下「保存并确认」后区块仍待核对。
  - `control()` 新增参数 `sec`，用来识别目标区块。
  - 新增表驱动单测 `TestEditConfirms`，覆盖三种情形：只改目标区块的假设、目标区块原样保存、整文档只改另一区块的假设。三条在修复前都失败。
- **plan.md 4.9**：
  - 补上 `#/waiting` 路由与首次打开的路由规则；
  - 筛选写为分段控件「全部 / 待核对 / 过渡项」；
  - 写明断开连接时的提示行，附可复制的 `pair serve --open`；
  - 写明字词差异只在区块待核对且有确认原文时可切换。
- **plan.md 头部与 §2**：去掉「当前处于阶段 1」，DX 重构标为已完成。
- **pair_product_design.md 4.4**：筛选措辞同步。
- **plan.md 中的迁移记录改写为现行描述**：
  - 4.7 去掉已删除的 RPC、消息与字段清单，`UpdateResponse` 与 `Hook` 消息写成现有字段；
  - 4.8 迁移 SQL 只保留新表结构，旧表处理改为一句说明；
  - 4.9 与 4.11 删掉「删除」条目；
  - 4.2 与 4.4 去掉旧目录与旧命令的对照。

## 二、插件

- **`plugin/claude-code/.mcp.json`**（新增）：注册 stdio 服务 `pair`，命令 `pair mcp`。插件加载后工具名为 `mcp__plugin_pair_pair__<tool>`，七个工具实测全部可用。
- **`hooks/hooks.json`**：只保留 `PreToolUse` → `pair hook before-tool`，matcher 收窄为 `Edit|Write|MultiEdit|NotebookEdit`。Hook 只判断这四个工具，收窄后其他工具调用不再启动 `pair` 进程。
- **`plugin.json`**：版本升到 `0.2.0`，描述改为「pair MCP 工具读写可视化文档并与开发者实时协作，Hook 保护 .pair/ 不被直接编辑」。
- **`marketplace.json`**：描述改为「pair MCP 工具、.pair/ 写保护与可视化协作指引」。
- **`skills/pair/SKILL.md`**（重写）：
  - **工具入口**：优先 MCP，缺失时用同名 CLI；不用编辑工具改 `.pair/**`。
  - **两层真相**：已确认区块是硬规则，待核对内容与假设可推翻，或用 `ask` 升级。
  - **读写流程**：`lookup`、`show`、`update`，以及 `base` 与假设 Frontmatter 的写法。
  - **可视化写法**：`mermaid`、`pw-layout`、`pw:compare`、`pw:scenarios`、`pw:workaround` 与 `@module#sec`。
  - **`ask`**：时机，五种结果（选择方案并附备注、自定义回复、按默认继续、暂不决定、`cancelled`）各自的做法；早期没有文档时可省略 `targets` 与 `default_option`。
  - **`review`**：逐区块的 `confirmed / edited / noted / untouched`，以及差异、意见与新 `base` 的用法。
  - **轻迁移**：先建骨架，再渐进补齐，`baseline: true` 对应 CLI 的 `--baseline`。
  - **合并冲突**：先 `show`，再用 `update --base` 提交整个文档。
- `claude plugin validate .` 通过。唯一的提示是插件没有图标，提交插件目录时才需要。

## 三、周边文档与旧概念清理

- **README**：
  - 产品描述改为 MCP 加可视化文档加阻塞协作；
  - `pair init` 不再带 `--git-hooks`；
  - 补充轻迁移三步、插件的三部分内容、其他 MCP 宿主的接入方式，以及命令一览。
- **AGENTS.md**：
  - 不经常驻进程的命令改为 `init`、`check`、`merge-driver`；
  - 写明 `internal/mcp` 与 `internal/cli` 都不依赖 `core`；
  - 写明 `internal/output` 是两个入口共用的文本渲染；
  - 更新 `accept-claude.sh` 的验收内容与依赖（`jq`、`curl`）；
  - 本地调试补充三点：工作台一次性令牌；`pair mcp` 不按构建指纹重启常驻进程，重新编译后先 `pair serve --stop` 再重启会话；`--debug=mcp,hooks`。
- **测试中的旧概念**：
  - `decisions/` 示例改为不受管的 `notes/`；
  - 删除 `--git-hooks`、`before-stop` 与 `Pair-Skip` 的反向断言；
  - `--kind decision` 改为 `--kind page`；
  - 修正与函数名不符的测试注释（`TestCheckDiffMissing`）。
- **保留的历史内容**：
  - `internal/store` 已有迁移的 SQL 与迁移测试，规则是不改已有迁移；
  - `handoff/` 下各阶段的交接记录；
  - plan §2 对已完成步骤的概述；
  - 产品设计文档中「没有暂存、发送、闭环与会话锁」一类的定位描述，它们说明产品不做什么。
- **全仓扫描结果**：在最后一次提交上重新扫描，除上面保留的历史内容外，`git-hook`、`Pair-Skip`、`pair drain/bind/stage/trigger`、`before-stop`、`retracted`、`.pair/decisions/` 均无残留。
- **CI**：`ci.yml` 与 `release.yml`（goreleaser）只用 `pnpm`、`buf`、golangci-lint 与 `go test`，不涉及已删除的命令，无需改动。

## 四、终验中发现并修复的缺陷

- **MCP 结果被宿主替换成 JSON**（`b01a1d0`）：
  - **现象**：Claude Code 2.1.334 在工具结果带 `structuredContent` 时，只把这段 JSON 字符串作为 `tool_result` 交给模型，`content` 中的文本被丢弃。模型因此看不到 `internal/output` 渲染的状态标注、「下一步」与「修复操作」。
  - **原因**：`internal/mcp` 原先同时返回 CLI 文本与响应 JSON。testscript 用的是 go-sdk 客户端，能分别读到两者，所以没有暴露。
  - **修复**：工具结果只保留文本内容。testscript 的 `mcpcall` 遇到 `structuredContent` 时以 1 退出，钉住这一行为。plan 4.6 同步了措辞与理由。
- **停止常驻进程时误报超时**（`a6fe4ad`）：
  - **现象**：`mcp.txtar`「常驻进程重启不算取消」一段曾多次报「常驻进程未能在 5s 内退出」，并残留后台进程。
  - **推断**：等待中的 `pair mcp` 收到关闭通知后立即重连，旧实例一释放文件锁就拉起新实例。`Stop` 只看锁有没有释放，在两次轮询之间被新实例抢到锁时，就误判旧实例没有退出。
  - **修复**：锁被另一个 pid（取自 `daemon.json`）持有时，也算旧实例已退出。plan 4.1 已同步。
  - **验证情况**：修复后在并发跑 race 测试的负载下连续 8 次通过。但这不能证明修复有效：清理残留进程之后、修复之前，失败就已经不再出现（连续 9 次通过）。这个根因是推断，没有抓到现场日志。

## 五、accept-claude.sh

脚本在临时仓库中用真实的 `claude -p --plugin-dir plugin/claude-code --model haiku` 会话验收。每个会话用 `--session-id` 指定 ID，用来核对请求归属。开发者的回应由脚本模拟：先用 `pair serve` 给出的一次性地址换取 Cookie，再带着 Cookie 调 Connect 的 `ListRequests`、`Edit` 与 `Respond`。

1. **MCP 读写**：
   - 依次调用 `list`、`show`、`update`；
   - `show` 返回区块状态与 `base`；
   - `update` 写入后区块转为待核对。
2. **写保护**：
   - 原生 `Edit` 改 `.pair/modules/discover.md` 时被 `PreToolUse` 拒绝，原因指向 MCP `update`；
   - `.pair/` 下所有文件的哈希保持不变。
3. **`ask`**：
   - 后台会话发起拍板，按会话 ID 找到请求；
   - 回应前会话保持阻塞；
   - `Respond` 选择 `opt-b` 并附备注后会话结束，结果带回方案与备注，最终回复包含 `opt-b`。
4. **`review`**：
   - 后台会话发起过目；
   - 脚本经 `Edit` 就地改区块，再 `Respond` 附区块意见与总体意见；
   - 结果含相对过目起点的差异、意见、总体意见与最新 `base`。
5. **并发**：
   - 两个会话各自 `ask`，得到不同的请求；
   - 回应甲后只有甲结束，乙仍在运行且请求仍在等待；
   - 回应乙后乙结束，两边各自只拿到自己的备注。

## 终验结果

以下命令都在最后一次提交上运行，结果均为通过：

- `claude plugin validate .`：通过，只有缺少图标的提示。
- `pnpm -C web build && pnpm -C web lint`：通过，oxlint 无输出。
- `go build -o bin/pair ./cmd/pair`：通过。
- `go test ./...`：全部 ok，包括 `cmd/pair` 的 testscript 端到端用例。
- `go test -race ./internal/...`：全部 ok。
- `golangci-lint v2.15.0 run ./...`：0 issues。
- `scripts/accept-claude.sh`（Claude Code 2.1.334，haiku）：19 项全部 ok，结束后没有残留的常驻进程或 `pair mcp` 进程。
  - 修复前的首轮运行有 4 项失败，原因都是模型只看到 JSON（见第四节）；阻塞、并发与写保护在首轮就已通过。
  - 抽查 `review` 的结果，模型收到的是完整文本：逐区块结果、统一差异、意见、最新 `base` 与「下一步」。

## 未覆盖的边界

- **真实会话只验收了「选择方案并附备注」**：
  - 自定义回复、按默认继续、暂不决定与开发者取消，由 `mcp.txtar` 与 core 单测经 go-sdk 客户端覆盖，没有在 `claude -p` 中逐一跑过；
  - 交互式 Claude Code 中按 Esc 中断等待也没有在真实会话中跑过。按 plan 4.11 的实测结论，宿主会结束 `pair mcp`，对应 `mcp.txtar` 中结束进程的用例。
- **「下一步」措辞以 CLI 为准**：
  - `internal/output` 由 CLI 与 MCP 共用，经 MCP 调用时「下一步」也写成 `pair update ... --base`；
  - SKILL 写明其中的 `pair <命令>` 对应同名 MCP 工具、`--选项` 对应同名参数，Hook 的拒绝原因同时给出了两种写法；
  - 验收时没有放行 Bash，模型按「下一步」行动的情形没有在真实会话中验证；
  - 如果要按入口区分措辞，需要给 `output` 增加入口参数。
- **`review` 区块同时被编辑又附了意见时**，结果标为「附意见」，差异照常附上，不单独标「开发者已编辑」。SKILL 写的是「区块被改过时附差异」，不绑定在 `edited` 上。
- **`Stop` 的竞态根因是推断**，见第四节。如果「常驻进程未能在 5s 内退出」再次出现，先在失败现场看 `daemon.json` 中的 pid 与持锁进程。
- **CI 不跑插件校验与真实会话验收**：前者需要 claude CLI，后者需要登录与用量，都留在本地执行。
- **`accept-claude.sh` 只在 macOS 与 Linux 上能跑**：它依赖 bash、`uuidgen`、`curl` 与 `jq`。
- **插件没有图标**：只有提交插件目录时才需要。
