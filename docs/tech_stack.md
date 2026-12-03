# Pairwise 技术选型

> 本文记录 Pairwise 各模块的技术选型与工程决策依据，产品形态与架构见 [产品与架构设计](pair_product_design.md)。选型原则是优先采用成熟库并按官方推荐方式搭建，产品核心逻辑（区块切分、三路合并、确认状态计算）自行实现；运行时与依赖均跟随最新稳定版并固定版本。

---

## 1. 核心：Go 单二进制

- **语言与版本**：Go，通过 `go.mod` 中的 `toolchain` 固定为当前最新稳定版。写保护 Hook 在每次编辑工具调用时均会启动一次 `pair`，Go 具备毫秒级冷启动开销；交叉编译产出单个静态二进制文件，分发时不依赖额外运行时。
- **CLI 框架**：`spf13/cobra`。生态成熟，子命令组织、Shell 补全与帮助生成开箱即用。
- **配置**：`.pair/config.toml` 直接使用 `pelletier/go-toml/v2` 解析，环境变量仅承载少量覆盖项（例如 `PAIR_SESSION_ID`、`PAIR_HOME`、`PAIR_PORT`、`PAIR_RUNTIME_DIR`）。项目仅有一份配置文件，不引入 viper 等重量级配置框架。
- **常驻进程生命周期**：任意 CLI 命令或 MCP 工具检测到常驻进程未运行时自动在后台拉起，使用 `gofrs/flock` 文件锁保证每个用户（每个 `PAIR_HOME`）仅运行一个实例，并以工作树级文件锁保证同一工作树同一时刻只由一个实例托管。项目登记与工作台会话是用户级目录下的 JSON 文件，数据量极小，不为此引入数据库。
- **MCP 服务**：采用官方 Go SDK `modelcontextprotocol/go-sdk`（v1.x），`pair mcp` 通过其 stdio 传输暴露工具并读取 `initialize` 中的客户端信息。协议细节交由 SDK 处理，Pairwise 仅负责工具到 RPC 的参数映射。
- **桌面通知**：`gen2brain/beeep`，以统一接口覆盖 macOS、Linux（D-Bus / `notify-send`）与 Windows 桌面通知，调用失败仅记录日志。
- **日志**：标准库 `log/slog`。

## 2. 文档解析与合并

该部分为产品核心逻辑，除基础 Markdown 与 YAML 解析外全部自行实现。

- **Markdown 解析**：`yuin/goldmark`，仅用于准确识别代码块、标题与 HTML 注释的位置，避免将代码块或注释中的 `##` 误判为区块边界。文档读写一律基于原文字节区间切分与拼接，不经过「解析为 AST 再重新序列化为 Markdown」的往返，确保 Git Diff 中仅出现真正修改的行。
- **Frontmatter**：`go.yaml.in/yaml/v3`，即 YAML 官方组织接手维护的 yaml.v3（原 `gopkg.in/yaml.v3` 仓库已归档）。写回时使用 Node API，保留原有键序与注释。
- **区块级三路合并**：自行实现。按 `<!-- #id -->` 将文档切分为扁平区块，对 base、当前文件与提交内容逐块比对，同一区块两侧均有改动时判为冲突。冲突输出与审阅返回的人工编辑差异均采用统一格式差异，由 `aymanbagabas/go-udiff` 生成；工作台中按需切换的字词级差异由前端实时计算。
- **`scope` 匹配**：`bmatcuk/doublestar/v4`，支持 `**` 跨目录 Glob，全局忽略规则复用同一套匹配实现。
- **哈希**：标准库 SHA-256，`confirmed_hash` 与 `--base` 均取前 12 位十六进制。

## 3. Git 集成

- **直接调用系统 `git` 命令，不使用 `go-git`**。`go-git` 对多 Worktree、`rev-parse --git-dir`、合并驱动与 Git 钩子等场景支持不完整，在大仓库上性能明显偏弱；而开发者环境必然已安装 `git`，直接调用可确保行为与日常 Git 操作完全一致。
- 涉及的能力包括：定位 `$GIT_DIR`、读取工作树与分支区间差异（`check --diff`）、沿历史回溯 `confirmed_hash` 对应的确认原文、注册自定义合并驱动。工具不安装任何 Git 钩子。

## 4. 本地运行态存储

- **结构化状态**：阻塞请求（`ask` / `review` 及其回应）与事件日志存入 `$GIT_DIR/pair/` 下的 SQLite，驱动选用纯 Go 实现的 `modernc.org/sqlite`，不依赖 cgo，不影响跨平台交叉编译。等待者仅驻留在常驻进程内存中，不落库。
- **确认原文**：按 `confirmed/<hash>` 存为文件，本地未命中时沿 Git 历史回溯后缓存。
- **基准快照**：按 `bases/<hash>` 直接存为文件，按 7 天或 100 份 LRU 淘汰；内容已进入 Git 对象库时可直接回退读取。
- **文件监听**：`fsnotify`，监听 `.pair/` 与 `.git/HEAD`。

## 5. 进程间通信与接口契约

- **单一 HTTP 接口、双入口**：常驻进程基于标准库 `net/http` 同时监听用户私有的 Unix Domain Socket（供 CLI 与 MCP 服务调用）与 `127.0.0.1` 固定端口（默认 `7247`，供工作台调用；被占用时退回随机端口），两侧共享同一套处理逻辑。全平台统一使用 Unix Domain Socket（Windows 10 1803 起原生支持），不再单独实现 Named Pipe。受系统 Socket 路径长度上限约束（macOS 为 104 字节），Socket 文件放在用户运行目录中，以 `PAIR_HOME` 路径哈希命名。
- **项目是请求数据**：参考 Codex app-server「进程按用户唯一、工作目录是请求参数、状态挂在资源上」的做法，常驻进程不绑定项目，每个请求在消息体中携带项目 ID 并路由到对应项目；不为此引入自定义请求头，也不照搬其 JSON-RPC 与 WebSocket 协议，仍沿用 ConnectRPC 与 SSE。
- **推送采用 SSE**：推送仅需从常驻进程单向发往工作台，工作台写操作通过普通 HTTP 请求完成，因此无需引入 WebSocket。事件按项目内递增的序号持久化，订阅单个项目时断线重连凭 `Last-Event-ID` 补发，`pair watch --jsonl` 消费当前项目的事件流；工作台订阅全部项目的实时合流，重连后整体刷新，不为跨项目续传另设序号。
- **接口契约**：ConnectRPC + buf。`.proto` 契约文件保存在仓库中，统一生成 Go 服务端、Go 客户端（CLI 与 MCP 服务）与 TypeScript 客户端（工作台）。阻塞等待采用普通一元 RPC，由客户端上下文控制超时与取消，无需额外长连接协议。
- **本地端口安全**：`pair serve --open` 生成一次性访问令牌附在工作台地址中，服务端同时校验 `Host` 与 `Origin`，防御 DNS 重绑定与跨站请求。

## 6. Web 工作台

- **技术栈**：React + TypeScript + Vite。组件基于 shadcn/ui（Radix + Tailwind），遵循 macOS 交互范式；动效使用 Motion（原 framer-motion）；服务端状态通过 TanStack Query 管理，收到 SSE 事件后使对应查询失效并重新拉取。
- **窄屏优先**：布局按 400–520px 的伴随宽度设计，使用 Tailwind 断点在更宽视口下让方案卡片并排展示，不设最小宽度限制。
- **就地编辑**：使用 CodeMirror 6（`@uiw/react-codemirror` + `@codemirror/lang-markdown`）编辑区块的 Markdown 源码，保存时将原文提交给常驻进程执行合并与写回；不采用所见即所得编辑器，避免改写 Markdown 字节从而破坏原文字节区间写回。
- **字词差异**：使用 `diff`（jsdiff）在前端计算，仅在开发者切换「对比确认原文」时按需渲染。
- **文档仅在 Go 端解析一次**：常驻进程将区块、预设组件与大纲条目以结构化数据下发，前端不重复解析 `pw:` 注释指令，避免双解析器产生语义分歧。区块正文使用 `react-markdown` + `remark-gfm` 渲染。
- **Mermaid**：使用官方 `mermaid` 包渲染，缩放与平移由 `panzoom` 实现，节点点击通过 Mermaid 节点 ID 映射回对应区块。
- **分发**：前端构建产物通过 Go `embed` 嵌入二进制，`pair serve --open` 一条命令即可打开工作台。
- **桌面端与 IDE 面板（后续阶段）**：桌面端优先采用 Wails v3 封装，复用同一套 Go 与 Web 代码；若届时 Wails v3 尚未稳定，改用 Tauri 包裹本地页面。IDE 面板通过 Webview 加载同一本地工作台。

## 7. 宿主插件

- **Claude Code 插件**（本轮）：通过 `.mcp.json` 注册 `pair mcp`，通过 `hooks/hooks.json` 保留 `PreToolUse` 写保护（`pair hook before-tool`），连同 `SKILL.md` 一并打包分发。插件本身不包含业务逻辑。
- **OpenCode 插件**（后续）：同样仅注册 MCP 服务或封装 CLI 调用，不包含独立业务逻辑。

## 8. 工程化

- **构建与发布**：使用 GoReleaser 产出多平台二进制，并同步更新 Homebrew tap。
- **CI**：项目初始化即接入 GitHub Actions，运行 `golangci-lint`、前端构建与全部测试。
- **测试**：以 `rogpeppe/go-internal/testscript` 为主，每个用例在临时创建的真实 Git 仓库中执行完整 CLI 流程，覆盖区块合并、合并驱动、阻塞请求回应与 `check --diff`，不使用 Mock；MCP 工具使用官方 SDK 客户端通过真实的 `pair mcp` 子进程测试。合并算法等纯逻辑另配表驱动单元测试。
