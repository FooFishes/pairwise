# Pairwise 开发指引

本文面向在本仓库中开发 Pairwise 的开发者与 Agent。产品概览见 [README](README.md)；修改任何行为前请先阅读 [开发计划与补充约定](docs/plan.md)，它是现行规则的唯一事实源。

## 文档分工

- [docs/pair_product_design.md](docs/pair_product_design.md)：产品形态与架构设计，说明系统的目标形态。
- [docs/tech_stack.md](docs/tech_stack.md)：各模块的技术选型与工程决策依据。
- [docs/plan.md](docs/plan.md)：交付范围、包结构、补充约定与验收标准。其他设计文档与之冲突时以本文为准；实现变更规则时需同步更新。

## 开发环境

- **Go**：版本由 `go.mod` 中的 `toolchain` 固定，`go` 命令会自动下载。
- **前端**：Node 24 与 `web/package.json` 中 `packageManager` 指定的 pnpm（建议使用 Corepack）。
- **代码生成工具**：`buf`、`protoc-gen-go` 与 `protoc-gen-connect-go` 均作为 `go.mod` 的 `tool` 依赖管理，直接通过 `go tool` 调用，无需单独安装。

## 常用命令

- 安装前端依赖：`pnpm -C web install --frozen-lockfile`
- 修改 `proto/` 后重新生成代码：`go tool buf lint && go tool buf generate`（同时生成 `gen/` 与 `web/src/gen/`，两处均不手改）。
- 构建工作台前端：`pnpm -C web build`（产物写入 `web/dist/`，由 `web/embed.go` 嵌入二进制）。
- 构建二进制文件：`go build -o bin/pair ./cmd/pair`
- 运行测试：`go test ./...`；涉及并发改动时加跑 `go test -race ./internal/...`。
- 运行单个端到端用例：`go test ./cmd/pair -run TestScript/<脚本名>`
- 代码检查：`go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...` 与 `pnpm -C web lint`（版本与 CI 保持一致）。
- 校验 Claude Code 插件：`claude plugin validate .`

## 代码结构

包结构与依赖方向见 `docs/plan.md` 第 3 节。开发时需遵守以下边界：

- `internal/cli` 与 `internal/mcp` 均不依赖 `internal/core`。除 `init`、`check`、`merge-driver` 外，所有命令与 MCP 工具一律经 `internal/client` 通过 Unix Socket 调用常驻进程。
- 面向模型的输出文本（结果、「下一步」与「修复操作」）统一在 `internal/output` 渲染，CLI 与 MCP 共用，避免重复维护两套措辞。
- `internal/mcp` 仅负责工具定义与参数映射。`ask` 与 `review` 在其中阻塞等待，期间定时发送进度通知，宿主断开时取消请求。
- `internal/core` 直接实现生成的 `PairServiceHandler`，承载全部业务判断；`internal/hook` 仅负责宿主 JSON 的解析与渲染。
- 文档读写基于原文字节区间拼接，不经过语法树往返；任何改动都必须保证未改动区块与 Frontmatter 的字节完全不变。
- 文件监听回调中绝不写入 `.pair/*.md`。
- SQLite 表结构变更一律追加新迁移，不修改已有迁移。

## 测试规范

- 端到端用例位于 `testdata/script/*.txtar`，使用 testscript 在临时 Git 仓库中运行真实二进制；`cmd/pair/script_test.go` 提供 `grab`、`http`、`poll`、`sleep` 等自定义命令。
- 不使用 Mock：涉及 Git、文件系统或常驻进程的场景均使用真实实现。
- 改动 MCP、Hook、插件或阻塞请求后，在已登录 Claude Code 且安装 `jq`、`curl` 的环境中运行 `scripts/accept-claude.sh`。该脚本使用真实的 `claude -p --plugin-dir plugin/claude-code` 会话，并以工作台身份调用 `Respond` 模拟开发者，验收以下行为：
  - MCP 读写工具正常工作；
  - `.pair/` 写保护生效；
  - `ask` 与 `review` 阻塞后按回应解除，结果返回修改差异与意见；
  - 两个并发会话互不干扰。
- 纯逻辑模块（如合并算法、区块切分）配表驱动单元测试；用例宁精勿碎，聚焦关键行为。

## 本地调试

- 常驻进程按用户唯一，数据目录为 `$PAIR_HOME`（默认 `~/.pairwise`）：日志位于 `daemon.log`，运行信息位于 `daemon.json`，项目登记位于 `projects.json`。各项目的运行态仍在 `$GIT_DIR/pair/`。
- 调试开发中的二进制时务必隔离环境，避免影响日常使用的常驻进程与其中等待的会话：`export PAIR_HOME=/tmp/pair/home PAIR_RUNTIME_DIR=/tmp/pair PAIR_PORT=0 PAIR_NO_NOTIFY=1`（`PAIR_PORT=0` 使用随机端口）。
- 停止常驻进程：`pair serve --stop`（全部项目随之关闭）。重新编译后，CLI 检测到构建指纹变化会自动重启常驻进程。
- Socket 位于运行目录下的 `pair-<uid>/`。macOS 路径上限为 104 字节，临时目录路径较深时可设置较短的 `PAIR_RUNTIME_DIR`（例如 `/tmp/pair`）。
- 观察当前项目的实时事件流：`pair watch --jsonl`；查看登记的项目：`pair project list`。
- 工作台地址由 `pair serve` 输出，默认为固定的 `http://127.0.0.1:7247`，无需认证。工作台「设置」或 `$PAIR_HOME/config.toml` 中 `auth = true` 或 `host` 为非回环地址时开启认证，地址附带一次性 `?token=`，浏览器换取会话 Cookie 后令牌即作废，会话在常驻进程重启后依然有效。
- `pair mcp` 与宿主会话同生命周期，不会因构建指纹变化而重启常驻进程。重新编译后需先执行 `pair serve --stop`，再重启宿主会话。
- 调试插件：`claude -p --plugin-dir plugin/claude-code --debug=mcp,hooks` 可输出 MCP 连接、工具调用与 Hook 日志。会话 ID 取自 `CLAUDE_CODE_SESSION_ID`，未设置时默认为 `mcp-<pid>`。
- 在临时仓库中试用时，请将二进制置于独立路径并按上文隔离环境，避免与其他运行中的常驻进程共用构建指纹与数据目录。

## 开发约定

- 保持代码简洁，不保留兼容层与死代码，优先采用成熟库。
- 代码注释仅说明做什么与为什么，使用中文与半角标点。
- 面向用户与模型的文案遵循全角中文标点与直角引号「」，统一核心术语（决策、审阅、工作台、常驻进程、基准哈希）；CLI 成功输出附带「下一步」，失败输出附带可直接执行的「修复操作」。
- 界面设计保持克制，遵循 macOS 交互范式，不添加冗余解释性文案。
- 提交信息规范：每次提交只做一件事，格式为英文 `type(scope)` 加中文标题，例如 `fix(core): 每次请求同步分支与配置`。
