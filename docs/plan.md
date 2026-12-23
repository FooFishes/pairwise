# Pairwise 开发计划

> 本文是 [产品与架构设计](pair_product_design.md) 与 [技术选型](tech_stack.md) 的落地计划，记录交付范围、分阶段顺序、包结构、设计文档未写明之处的补充约定与验收标准。补充约定即现行规则，实现变更规则时需同步更新本文。

---

## 1. 交付范围

- **本轮交付**：Go 单二进制 `pair`（全功能 CLI + 用户级常驻进程 + stdio MCP 服务 `pair mcp`）、内嵌的多项目本地 Web 工作台（宽窗口带侧栏，窄窗口为单栏）、Git 合并驱动、Claude Code 插件（MCP 注册 + `.pair/` 写保护 Hook + `SKILL.md`）、CI 与 GoReleaser 配置。
- **后续阶段（本轮不做）**：Desktop 桌面端、IDE 内嵌面板、OpenCode 插件。
- **跨平台支持**：支持 macOS、Linux 与 Windows，CI 在三个平台上运行全部检查与测试；仓库通过 `.gitattributes` 固定 LF 检出，确保测试数据不受 `core.autocrlf` 影响。
- **发布配置**：CI 与 GoReleaser / Homebrew tap 仅提供配置文件，本地无法验证实际发布。

## 2. 阶段

每个阶段均为最终形态的纵向切片，不做过渡性 MVP，也不为旧形态保留兼容层：旧命令、旧 RPC、旧表与旧页面在对应步骤中直接移除。

- **已完成 · 重构前形态**：阶段 0 脚手架、A 文档引擎、B CLI 与常驻进程、C Web 工作台、D 会话与宿主接入。
- **已完成 · 文档重构**：三份文档落定新闭环、接口契约与验收标准。
- **已完成 · DX 重构实现**，按以下顺序落地，每步完成后全部测试通过再进入下一步：
  1. **文档模型与存储**：两层状态、合并引擎仅处理模块与流程、第 3 条 SQLite 迁移、仅加载 `modules/` 与 `flows/`。
  2. **核心与 CLI**：新 proto 契约；`update --baseline`、`confirm`、`ask`、`review`、`wait`；移除旧版反馈队列、会话与 Git 钩子相关命令及 RPC；`check` 仅保留语法、引用与 `--diff` 规则；`init` 轻迁移。
  3. **MCP 与通知**：`internal/mcp`、`pair mcp` 与系统桌面通知。
  4. **Web 工作台**：窄屏伴随布局、等待列表、决策卡片、文档审阅、就地编辑与按需字词差异。
  5. **宿主接入与周边**：插件改为 `.mcp.json` + `.pair/` 写保护 Hook，重写 `SKILL.md`、`scripts/accept-claude.sh`、`testdata/script/*.txtar`、`README.md` 与 `AGENTS.md`。验收时使用真实的 `claude -p --plugin-dir plugin/claude-code` 会话跑通 MCP 阻塞调用。

- **已完成 · 项目解耦**：常驻进程由每个工作树一个改为每个用户一个，项目成为请求里的数据；工作台改为固定地址、可长期打开、承载全部项目，新增项目登记与 `pair project` 命令。原有的工作树级常驻进程、随机端口与单项目工作台直接移除，不保留兼容层。

- **进行中 · 文档可读性改造**：计划与分阶段交付见 [redesign_plan.md](redesign_plan.md)。已落地阶段 0：写作规范与区块的组织方式写入 `SKILL.md`，见 4.12 节。已落地阶段 2：源文件改用新格式，新增草图文件与 `pair export`，见 4.2、4.3 与 4.6 节；格式的完整规则见 [redesign_format.md](redesign_format.md)。已落地阶段 3：工作台在隔离的 iframe 里显示草图，草图预设随 `pair` 一起提供，见 4.9 节「草图」。已落地阶段 4：开发者主动提意见、规则与草图文字的原位编辑、项目的总览与改动、会话活动，见 4.4、4.9 与 4.13 节。

每个阶段的完成标准：`go build ./...`、`go vet ./...` 与全部测试通过，并在临时 Git 仓库中使用真实二进制跑通该阶段功能。

## 3. 包结构

```text
cmd/pair/            入口，仅调用 internal/cli
proto/pair/v1/       ConnectRPC 契约（唯一接口事实源）
gen/pair/v1/         buf 生成的 Go 代码（仅重新生成，不手改）
internal/doc/        Markdown 解析：Frontmatter、扁平区块、单元与条目、带类型的块、草图引用、引用、归一化与哈希、写回、导出
internal/merge/      文档级三路合并（Frontmatter 按键 + 正文按区块）与草图的三路合并，供 update、工作台编辑与 merge-driver 共用
internal/gitx/       对系统 git 命令的薄封装
internal/repo/       定位工作树与 $GIT_DIR、初始化 .pair/、读取 config.toml、加载 .pair/ 全部文档、scope 匹配
internal/store/      $GIT_DIR/pair/ 运行态：SQLite（阻塞请求、意见队列、改动记录、事件）与 bases/、confirmed/ 快照
internal/check/      语法与引用校验、check --diff，可脱离常驻进程运行
internal/core/       单个项目的业务操作，直接实现生成的 PairServiceHandler 接口；管理阻塞请求的等待者
internal/daemon/     用户级常驻进程：文件锁、UDS + TCP 监听、常驻进程配置、项目登记与按项目路由、Host/Origin 校验与可选的访问令牌、SSE、文件监听、桌面通知
internal/client/     CLI 与 MCP 侧：发现或拉起常驻进程、登记当前项目、Connect 客户端、SSE 订阅
internal/output/     面向模型的文本渲染（「下一步」与「修复操作」），CLI 与 MCP 共用
internal/mcp/        stdio MCP 服务：工具定义与参数映射
internal/cli/        cobra 命令行
internal/hook/       宿主 Hook 输入输出适配（Claude Code JSON）
web/                 React + Vite 多项目工作台；web/embed.go 通过 embed 打包 web/dist
preset/              草图预设：sketch.css（样式层与组件层）与 sketch.js（行为层与运行时），通过 embed 打包，不依赖任何显示端
plugin/claude-code/  Claude Code 插件：.mcp.json、hooks/hooks.json 与 SKILL.md
scripts/             需要真实宿主的手动验收脚本
testdata/script/     testscript 端到端用例
```

依赖方向：`cli → {client, output, mcp}`；`mcp → {client, output, repo}`；`client → {gen, daemon}`；`core → {daemon, doc, merge, repo, store, check, gitx, output}`；`daemon → {gitx, repo, preset}`；`check → {doc, repo, gitx}`；`merge → doc`。`core` 用 `output` 把意见队列整理成交给 Agent 的文字。`core` 实现 `daemon.Service`，由 `cmd/pair` 把它的工厂经 `cli` 交给 `daemon.Run`，`daemon` 与 `cli` 都不依赖 `core` 的具体实现。`cli` 与 `mcp` 均不依赖 `core`，只有 `init`、`check`、`merge-driver` 这类必须脱离常驻进程运行的命令直接调用 `check`、`merge` 与 `repo`。`core → hook`、`cli → hook`：`internal/hook` 仅负责宿主 JSON 的解析与渲染，不含业务判断；`cli` 仅使用它读取事件名与输入中的工作目录。

## 4. 补充约定

以下记录设计文档未写明、实现阶段确定的具体规则。

### 4.1 进程与通信

- **常驻进程按用户唯一**：常驻进程不属于任何项目。每个用户级目录（`$PAIR_HOME`，默认 `~/.pairwise`，权限 `0700`）仅运行一个实例，托管全部登记的项目；项目只是请求里的数据，状态挂在项目上而不是进程或连接上。该目录存放 `daemon.json`（运行信息）、`daemon.lock`（单实例文件锁）、`daemon.log`、`projects.json`（项目登记）、`config.toml`（常驻进程配置）与 `sessions.json`（工作台会话，仅在开启认证时写入）。
- **不经常驻进程的命令**：`init`、`check`、`merge-driver` 在进程内直接执行（CI 与 `git merge` 期间不应拉起后台进程）；其余命令与 `pair mcp` 的全部工具一律经 Unix Socket 调用常驻进程，未运行时自动拉起。项目内的命令在连接前先于本地确认当前目录位于已初始化的工作树中，未初始化时直接报错，不拉起常驻进程。
- **常驻进程入口**：隐藏子命令 `pair daemon` 以前台方式运行常驻进程，自动拉起时以脱离终端的子进程执行（Windows 上分配独立隐藏控制台而非无控制台进程，避免每次调用 git 时弹出新控制台）。`pair serve` 可在任意目录执行，确保常驻进程运行并输出工作台地址；在已初始化的工作树中执行时顺带登记该项目，地址指向该项目（`#/p/<id>`）。`pair serve --stop` 停止常驻进程（全部项目随之关闭），等待其释放文件锁，或当文件锁已由另一 PID 持有时返回（正在等待的 `pair mcp` 会立即拉起新实例）。
- **项目**：项目即 Git 工作树，ID 为工作树根路径 SHA-256 的前 12 位十六进制。
  - **登记**：CLI 命令与 MCP 工具首次在某个工作树中执行时经 `OpenProject` 自动登记，无需事先操作；`pair project add [<dir>]`、`pair project remove [<dir>|<id>]`、`pair project list` 与工作台「添加项目」显式管理登记。登记表保存在 `$PAIR_HOME/projects.json`，跨重启保留；无法打开的工作树不会被登记。
  - **打开**：项目在首次被访问时打开，此后一直保持打开。打开时持有工作树级文件锁 `$GIT_DIR/pair/daemon.lock`，同一工作树同一时刻只由一个常驻进程托管；锁被另一个 `PAIR_HOME` 的实例或旧版本残留进程占用时报错并给出修复操作。
  - **无法打开的项目**：目录已不存在、不再是工作树根目录、尚未初始化或被占用的项目保留登记，在项目列表中带原因列出，每次访问时重试。已打开的项目仅在根目录消失时关闭；切换到没有 `.pair/` 的分支不关闭项目，内存中的等待者不受影响。
  - **移除**：`RemoveProject` 仅取消登记并关闭项目，不改动工作树中的任何文件；项目仍有等待回应的请求时拒绝，避免等待中的会话悬空。
  - **运行态**：项目的运行态仍位于各自的 `$GIT_DIR/pair/`（见 4.8 节），不集中到 `$PAIR_HOME`。
- **请求路由**：`PairService` 的每个请求在消息体的 `project` 字段携带项目 ID，常驻进程据此转给对应项目，不使用自定义请求头。项目未登记时返回 `NotFound`，修复操作为在项目目录中执行 `pair project add`。
- **Socket 路径**：运行目录依次取 `$PAIR_RUNTIME_DIR`、`$XDG_RUNTIME_DIR` 与系统临时目录；其下的用户私有目录 `pair-<uid>`（权限 `0700`，属主必须为当前用户，否则报错）中存放 `<PAIR_HOME 路径 SHA-256 前 16 位>.sock`；Windows 上私有目录名为 `pair`，访问控制交由 ACL，不校验属主与权限位。当路径连同结尾 NUL 超出系统上限（macOS 104 字节、Linux 108 字节）时报错，并给出设置更短 `PAIR_RUNTIME_DIR` 的修复命令。
- **运行信息**：`$PAIR_HOME/daemon.json` 记录 PID、Socket 路径、HTTP 端口、构建指纹、版本与启动时间。客户端每次建立连接时按该记录中的 Socket 连接（无记录时按规则推算），因此运行目录环境变量与常驻进程不同也可正常连接；文件锁被占用却无法连接时报错并给出 `kill <pid>` 修复命令。CLI 检测到构建指纹与自身不一致（升级或重新编译）时请求旧进程退出，待其释放文件锁后再拉起，并发的多个 CLI 最终连接至同一个新实例。构建指纹取可执行文件的大小与修改时间。
- **`pair mcp` 不按指纹重启**：`pair mcp` 与宿主会话同生命周期，版本可能旧于常驻进程。连接时不因指纹不一致请求常驻进程退出（避免旧会话与新 CLI 反复重启常驻进程），常驻进程未运行时按磁盘上的当前可执行文件拉起；调用因契约不兼容失败时返回错误，修复操作为重启宿主会话；当 `pair mcp` 新于常驻进程时重启会话无效，需先执行 `pair serve --stop`。
- **长时 RPC**：`Wait` 为普通一元 RPC，常驻进程的 HTTP 服务不设读写超时，等待时长由客户端上下文控制。
- **事件推送**：RPC 走 Connect，事件流采用独立的标准 SSE 端点 `GET /events`，每条事件带所属项目 ID。
  - **单个项目**：`GET /events?project=<id>` 通过 `id:` 字段携带项目内递增的序号，支持 `Last-Event-ID` 请求头与 `?since=` 参数补发；`pair watch --jsonl` 经 Unix Socket 读取当前项目的事件流，默认从 `Status` 返回的最新序号之后开始。
  - **全部项目**：不带 `project` 时为全部项目事件与项目登记变化的实时合流，不带 `id:`、不补发（各项目的序号各自独立，无法合成一个可续传的序号）；工作台只订阅这一条流，浏览器 `EventSource` 断线重连成功后整体刷新，补齐断线期间的状态。
  - **事件类型**：`doc_changed`、`branch_changed`、`request_changed`、`note_changed`（`ids` 分别携带文档 ID、请求 ID 与意见 ID），以及只出现在全部项目流中的 `projects_changed`（项目登记、移除，或项目能否打开发生变化）。
- **状态校准与配置**：每次请求开始时按当时的 HEAD 与磁盘内容校准分支与文档索引，紧随 `git checkout` 或外部编辑的命令不依赖文件监听的去抖延迟；文件监听仅负责推送事件。`.pair/config.toml` 随索引一同重新读取，内容无效时沿用上一份有效配置。配置项包括 `ignore_globs`（`check --diff` 忽略的源码路径）与 `ask_wait_timeout_secs`（CLI `ask` / `review` / `wait` 单次阻塞等待的默认秒数，内置默认 `90`）。
- **退出码**：成功为 0，业务错误与检查未通过为 1，用法错误为 2；常驻进程判定的参数或输入无效（`InvalidArgument`）同样为 2。CLI 等待超时、请求跳过或取消均不属于错误，退出码为 0。
- **常驻进程配置**：`$PAIR_HOME/config.toml` 在常驻进程启动时读取。工作台「设置」中的修改立即生效并写回该文件（按当前设置重写整个文件，文件中的注释不保留），不重启常驻进程；手动编辑后执行 `pair serve --stop`，下次拉起时生效；文件不存在时使用默认值，内容无效或含未知字段时常驻进程拒绝启动并给出修复操作。配置项为 `host`（工作台监听地址，默认 `127.0.0.1`）与 `auth`（是否开启工作台认证，默认 `false`）。
- **工作台地址**：工作台在 `host` 上监听固定端口，取 `$PAIR_PORT`，默认 `7247`，地址固定才能长期开着或收藏，无需每次执行 `pair serve`；端口被占用时退回随机端口并记入日志（CLI 与 MCP 不受影响），`PAIR_PORT=0` 表示始终使用随机端口，供测试使用。`host` 为 `0.0.0.0` 或 `::` 时，`pair serve` 与 `ui_url` 给出的地址使用 `127.0.0.1`，从其他机器访问时换成本机地址。`host` 无法监听（如不属于本机的地址）时常驻进程拒绝启动并给出修复操作，不退回随机端口。
- **工作台访问校验**：携带 `Origin` 的请求必须与 `Host` 同源；`host` 为回环地址（`localhost` 或回环 IP）时，`Host` 仅接受本机地址加工作台端口，防御 DNS 重绑定。`host` 为非回环地址时 `Host` 不受限（可经局域网地址、主机名或反向代理访问，此时 `Origin` 也可以是同一 `Host` 的 `https://`），认证始终开启。Unix Socket 入口不做以上校验，由文件权限隔离。
- **工作台认证**：默认不认证。`auth = true` 或 `host` 为非回环地址时开启：`pair serve` 每次输出的工作台地址附带一次性 `?token=`，首个请求换取 `HttpOnly; SameSite=Strict` 会话 Cookie 后令牌即作废，无会话的请求返回 401。会话保存在 `$PAIR_HOME/sessions.json`（权限 `0600`），有效期 30 天，常驻进程重启或升级后已打开的工作台无需重新换取。
- **退出顺序**：常驻进程退出时先以「常驻进程正在关闭」取消全部进行中的调用（等待中的请求保持 `pending`，见 4.11 节），待调用结束后逐个关闭项目（文件监听退出、存储关闭、释放工作树锁），最后释放单实例锁。
- **地址的获取**：`POST /url` 只在 Unix Socket 上开放，返回工作台地址与是否开启认证，开启认证时地址附带新签发的一次性令牌；HTTP 端口上不提供该端点。
- **就地修改访问设置**：`UpdateSettings` 在常驻进程内应用新的 `host` 与 `auth`，等待中的请求与已打开的项目不受影响。`host` 变化时先关闭原监听，再在同一端口上监听新地址（同一端口上的通配地址与具体地址在部分系统上不能共存）；新地址无法监听时恢复原监听，返回带修复操作的错误，配置文件不变。端口在常驻进程生命周期内不变，会话 Cookie 名与 `daemon.json` 都依赖它。已建立的连接不随监听关闭，之后的请求按新规则校验；已打开的事件流在重连前照常推送。修改成功后各项目的 `ui_url` 随之更新。会话状态始终加载，关闭认证再开启时已有会话继续有效。
- **修改者不失去访问**：发起修改的浏览器经原地址仍可达、认证由关变开时，`UpdateSettings` 的响应附带新签发的会话 Cookie；`host` 变化且原地址不再可达（新地址既不是 `0.0.0.0` 或 `::`，也不是浏览器所用的地址）时返回 `redirect`，即新地址加一次性令牌，工作台随即跳转。
- **预设的提供**：常驻进程在 `GET /preset/` 下提供 `sketch.css` 与 `sketch.js`，访问规则与工作台接口相同；工作台不打包预设，运行时读取。
- **桌面通知**：常驻进程在创建阻塞请求时发送系统桌面通知，标题为请求类型（「待决策」或「待审阅」）与项目名，正文为请求标题；平台不支持或发送失败时静默忽略，仅记录日志；环境变量 `PAIR_NO_NOTIFY` 非空时不发送通知，供测试使用。

### 4.2 文档模型

- **文档 ID**：`modules/` 与 `flows/` 中的文档 ID 全局唯一，且必须与文件名一致。`.pair/` 下其他目录与文件不加载、不校验。
- **分组**：Frontmatter 可以有 `group: 名称`，一篇文档最多属于一个分组，分组只决定工作台与 `pair list` 如何归类，不影响确认状态与引用。分组没有单独的登记，名称相同即为同一组，没有文档的分组随之消失。
- **前言区**：首个 `##` 之前的内容（如 `# 标题` 与导语）作为不受管的前言区参与合并，但不进入 `sections` 表，也不计算确认状态。
- **骨架文档**：模块文档可仅包含 Frontmatter 与前言区、不含任何 `##` 区块，`check` 不报错，便于轻迁移阶段先建立骨架。
- **引用**：正文中的 `@doc` 指整篇文档，`@doc#sec` 指区块或带类型的块，`@doc#sec/sub` 指区块里的小节或 `compare`、`scenarios` 块中的方案与场景；代码与 HTML 注释中的不算引用，`@` 前一个字符是字母或数字时（如邮箱）也不算。三种写法均由 `check` 校验可解析，工作台渲染为可跳转的链接。
- **源文件格式**：区块标题写成 `## 标题 {#id}`。区块里可以用 `###` 分小节，小节的锚点 `{#id}` 可以省略。没有小节的区块是一个单元，有小节时每个小节是一个单元，第一个 `###` 之前只能写区块的说明。方案对比、场景、过渡做法与草图引用都写成带类型的块：围栏代码块，首行为 ```` ```类型 标题 {#id 属性="值"} ````，类型为 `compare`、`scenarios`、`workaround` 与 `sketch`。完整规则见 [redesign_format.md](redesign_format.md) 第 2、3 节。
- **大纲条目**：一个单元自上而下由说明、视图、规则、例外四部分组成，结构由元素的种类与固定文字标出，不从格式推断层级：
  - 说明：标题与第一个列表、表格或带类型的块之间的段落，整段是一个条目；
  - 视图：紧跟说明的一个视图类的块（`sketch`、`compare`、`scenarios`）、一个表格或一个有序列表；带类型的块是一个条目，表格的每一行与有序列表的每一项各是一个条目；
  - 规则：视图之后、「例外：」之前的无序列表、表格与 `workaround` 块；列表项是条目，下级列表项是下级条目，表格的每一行是一个条目；
  - 例外：独占一行的「例外：」之后的无序列表，每个列表项是一个条目；
  - `###` 小节的标题是一个条目，小节里的条目是标题的下级条目；
  - 规则与表格行开头的 `(3)` 是编号，对应同一单元草图中 `n="3"` 的元素。
- **条目哈希**：条目原文（含下级条目）去掉所在层级的缩进与列表标记后，按归一化规则计算 SHA-256 前 12 位。有序列表的序号不计入，插入一项不会让其余各项变成新条目。
- **待核对条目**：`sections.<id>.pending` 记录待核对条目的哈希列表。条目哈希在列表中即为待核对，内容相同的条目同时待核对；列表中找不到对应条目的哈希不起作用，下次写入时清除。该字段与 `confirmed_hash` 同为受控字段，只由常驻进程写入。
- **区块哈希**：从 `##` 标题行起至区块末尾，去掉待核对条目所占的行（连同其后紧邻的空行；位于其他待核对条目内部的不重复去除）后，按设计文档的归一化规则（统一换行、去除行尾空白、去除首尾空行、保留行首缩进）计算 SHA-256 前 12 位；标题文字属于区块内容，修改标题同样计为改动。没有待核对条目的区块，哈希与全文哈希一致。确认原文同样不含待核对条目。
- **两层状态**：区块的 `confirmed_hash` 等于当前区块哈希时为「已确认」（`confirmed`），否则为「待核对」（`pending`），包括尚无 `confirmed_hash` 的新区块以及确认后又被改动的区块（保留原 `confirmed_hash` 供按需对比确认原文）。已确认区块中的待核对条目不属于强制规则：在已确认的区块下新增条目，区块保持已确认，只有新条目待核对。
- **可改的值**：条目文字中的花括号 `{90}` 是可改的值，工作台可原地改写，写回时只替换花括号内的字节。行内代码、HTML 中的花括号、转义的 `\{`，以及空的、以 `#` 开头或包含 `=` 的花括号都不是可改的值。
- **对模型的呈现**：`show` 与 MCP `show` 原样输出文档原文（可直接作为 `update` 的输入底稿），其后按区块顺序逐个标注状态，并在区块下逐条列出待核对条目的首行；待核对区块与待核对条目附固定提示：「待核对：非强制规则，与实测结果或新需求冲突时可修订，必要时发起 ask 决策」。原文里只有草图的引用，`show` 不输出草图的源码；`show <id#sec> --sketch` 只输出这个区块及其小节的草图，`show <id> --overview` 只输出总览草图。
- **草图文件**：草图存放在 `.pair/artifacts/`，按位置命名：总览草图为 `<文档 ID>.html`，区块的草图为 `<文档 ID>/<区块 ID>.html`，小节的草图为 `<文档 ID>/<区块 ID>/<小节 ID>.html`。一个单元最多引用一张草图，引用写成内容为空的 `sketch` 块。草图的改动不影响区块与条目的确认状态：区块哈希只按区块的文字计算。
- **scope 反查**：当 `lookup` 参数为目录时，按其中已跟踪与未跟踪的文件（排除 `.gitignore` 与 `ignore_globs` 忽略项）反查并取并集；无法展开文件且未被 `.gitignore` 忽略的目录（例如新建空目录）与其余路径（含尚不存在的路径）一样直接按 Glob 匹配；文件全部被 `ignore_globs` 忽略的目录报告为已忽略。
- **确认原文**：每次写入 `confirmed_hash` 时将区块归一化原文存入 `$GIT_DIR/pair/confirmed/<hash>`；未命中时沿 `git log -- <path>` 回溯并缓存，仍未找到时显示「未找到确认原文」。
- **整文件基准哈希**：`--base` 覆盖文档文件与文档引用的全部草图文件。文档没有草图时，`--base` 为文件原始字节的 SHA-256 前 12 位；有草图时，按文档与各草图的内容依次拼接后计算。每次对外输出时把这份内容存入 `$GIT_DIR/pair/bases/<hash>`；缓存未命中时沿该文件的 Git 历史逐版本计算哈希回退查找。

### 4.3 更新与合并

- **`update <id>`**：输入为完整文档（含 Frontmatter）。**`update <id#sec>`**：输入为单个区块，首行为 `## 标题 {#sec}` 时整体替换区块，否则保留原标题仅替换正文（沿用原区块标题后与末尾空行）。区块输入不接受 Frontmatter，以 `---` 行开头时拒绝；输入为空或仅含空白时按缺少输入拒绝；区块输入导致其余区块切分变化（未闭合的代码块或 HTML 注释吞掉后续区块，或夹带其他 `##` 标题）时拒绝写入。
- **写入草图**：`update <id#sec> --sketch <文件>` 写入区块的草图；`update <id> --sketch <区块 ID>=<文件>` 写入整篇文档中某个区块的草图，`--sketch` 可以重复；小节的键写成 `<区块 ID>/<小节 ID>`；`update <id> --overview <文件>` 写入总览草图。文字与草图一次写入，只交回草图时可以不带文字。交回的单元带引用而没有给出草图时，已有的草图文件保持不变，草图文件不存在时拒绝；交回的单元去掉引用，或整篇文档删除带草图的区块或小节时，删除草图文件；给出草图而单元里没有引用时拒绝。
- **`--base` 必填**：更新已有文档必须提供 `--base`，漏传时直接拒绝并按设计文档 7.1 节格式输出修复命令；仅新建文档时免传。
- **合并方式**：以基准快照为 base、磁盘当前文件为 ours、按输入构造的新文档为 theirs 执行三路合并。正文按区块 ID 合并（前言区视为一个区块），Frontmatter 按键合并，`pending` 按集合合并（一侧新增的保留，一侧移除的移除，不产生冲突）；某侧是否改动按归一化内容判断，但保留行尾两个及以上空格的 Markdown 硬换行（仅差换行符、空行或行尾零星空白不计为改动），两侧均改动且仅差空白不判为冲突；同一区块或同一键两侧均改动且结果不同即判为冲突，拒绝写入并输出统一格式差异。正文区块顺序与按 id 合并的序列顺序执行三路合并：仅一侧调整顺序时采用该侧，两侧以不同方式调整时记为冲突（`order`）；YAML 映射键序不参与语义比较，仅调整键序不算改动。未改动区块的字节与其来源版本完全一致，仅在合并后新出现的相邻处按该区块换行符补充空行；Frontmatter 无改动时原样保留字节，有改动时仅重新编码值变化的顶层键，其余顶层键（含其前注释）沿用 ours 或 theirs 的原文字节，单独编码的部分展开 YAML 别名；`sections` 中任一区块元数据变化时整个 `sections` 键重新编码。
- **无法按区块合并的已有文档**：包含未解决合并冲突（与 Git 一致，行首 `<<<<<<<` 至 `>>>>>>>`；围栏代码块内的开始标记视为示例，不计为冲突；冲突开始后的结束标记不受围栏影响）或 Frontmatter 非有效 YAML 的文档视为无法解析，区块 ID 重复的文档无法按区块对齐。两类情况均只接受整文档输入，且 `--base` 必须等于磁盘当前文件的整文件基准哈希，此时不做合并、直接覆盖；`confirmed_hash` 取自当前文件仍可读的 Frontmatter（Frontmatter 内的冲突取 ours 一侧），不可读时清空；可读时拒绝缺少 Frontmatter 的输入，原样提交的 Frontmatter 字节保持不变。`show` 与 `check` 对无法解析的文档输出该修复命令，区块 ID 重复的文档在按区块更新被拒绝时输出；无法解析的模块按可读 Frontmatter 继续参与 scope 反查，冲突解决前 `lookup` 仍可定位它。
- **合并驱动**：同一区块或同一键两侧均改动时写入冲突标记并以非零状态码退出，stderr 输出 `pair show` 与整文档覆盖的修复命令。Frontmatter 冲突时标记两侧均为合并结果，仅在冲突键上分别取 ours 与 theirs，键序相同；键序或按 id 合并的序列顺序冲突（`(order)`）时两侧分别采用 ours 与 theirs 的顺序。仅区块顺序冲突时不写标记，按 ours 顺序写入，stderr 列出两侧顺序与整文档覆盖命令。任一版本无法解析（例如已提交冲突标记）或合并基包含任意长度冲突标记时回退 `git merge-file` 按行合并并以非零状态码退出，避免仅保留 ours 一侧；stderr 说明原因，按行合并结果仍无法解析或存在冲突（冲突落在围栏代码块内时特别注明）时输出整文档覆盖命令，无冲突标记但仍无法解析时说明原因并输出整文档覆盖命令，可解析且无冲突时仅提示核对后执行 `git add`。
- **草图的合并**：`update` 与工作台编辑中，草图文件算作引用它的区块的一部分，总览草图算作前言区的一部分。一侧改草图、另一侧改同一区块的文字或草图时判为冲突，两侧结果相同时除外。Git 合并时，`init` 注册的 `merge.pair-sketch`（`pair merge-driver --sketch %O %A %B %P`）不读取三个版本，保留 `%A` 并以非零状态码退出，stderr 输出选择一侧并 `git add` 的修复命令；`.pair/.gitattributes` 中对应的规则为 `artifacts/** merge=pair-sketch`。
- **交叉合并**：`init` 另注册 `merge.pair-virtual`（`pair merge-driver --virtual --marker-size %L`）并设为 `merge.pair.recursive`。Git 合并多个合并基生成虚拟 base 时，可干净合并则照常按区块合并，仅区块顺序冲突时也按区块合并并以 base 的顺序为骨架（避免按行合并复制移动过的区块导致外层合并删除）；存在冲突、任一版本无法解析或含任意长度冲突标记时按行合并并以 0 退出，标记长度采用 Git 传入的 `%L`（长于外层），与 Git 文本合并生成的虚拟 base 一致。冲突处标记不等于任何一侧，外层合并检测到含标记的 base 即回退按行合并并报冲突，不会将与虚拟 base 相同的一侧误判为未改动而静默采用另一侧；`diff3` 风格下外层冲突中嵌套的内层标记更长，与外层标记区分，Frontmatter 仍按 ours 一侧可读。已初始化的仓库重新执行 `pair init` 即可生效。
- **合并驱动的修复命令**：修复命令中的文档 ID 依次取 ours、theirs、base 中第一个带 `id` 的 Frontmatter。
- **已知限制**：未执行 `pair init` 的克隆未注册合并驱动，Git 将回退按行合并；围栏代码块内的冲突无法与示例区分，不会触发检测。交叉合并中，若合并基之间仅有区块顺序冲突且一侧将顺序还原为原样，外层合并将采用另一侧顺序（不丢失内容）。
- **内容输入**：`update` 与 `ask` 支持从 `--file` 或 stdin 读取，MCP 工具直接从参数读取；面向模型的提示优先提供 heredoc（`<<'EOF'`）写法，宿主禁止创建临时文件时仍可直接提交；整文档与决策卡片提示另注明 `--file` 备选，区块输入较短仅提供 heredoc。
- **受控字段**：`update` 一律忽略输入中的 `confirmed_hash` 与 `pending`，结果中的 `confirmed_hash` 取自磁盘当前文件；Agent 仅能通过 `--baseline` 写入 `confirmed_hash`。
- **自动标记待核对条目**：`update` 写入时逐区块对比合并结果与磁盘当前文件的条目树，把 Agent 新增或改动的条目记入 `pending`，Agent 无需也无法手工标记。仅对磁盘上已有 `confirmed_hash` 的区块标记（尚未确认过的区块整体待核对，不再逐条记录）；`--baseline` 新增的区块不标记。对比规则：
  - 条目哈希在当前文件该区块中已存在（且原先不在待核对条目内部）的视为未变；原先待核对的仍然待核对；
  - 条目自身文字与当前文件同一层级的某个条目相同、只是下级有变化时，逐级向下对比，只标记变化的下级条目；与之对应的原条目本身待核对时，整条继续待核对；
  - 其余条目（新增，或自身文字被改动）整条标记，其下级不再单独标记。
  - Agent 删除或改动已确认的内容时，区块哈希随之变化，区块整体转为待核对，可对比确认原文；有序列表插入一项会改变其后各项的序号，同样使区块转为待核对。
- **`--baseline`**：本次 `update` 新增的区块（新建文档时为全部区块，向骨架或已有文档追加时为新出现的区块 ID）写入 `confirmed_hash`，用于将首次从已有代码抽取的文档以基线确认态入库；本次改动的既有区块仍保持待核对，其中新增或改动的条目照常记入 `pending`。
- **新建文档**：文件不存在时免传 `--base`，仅接受整文档输入，通过 `--kind module|flow` 指定目录（默认 `module`）。
- **成功输出**：写入采用临时文件加原子重命名；成功后输出新的整文件基准哈希（`base`），供连续更新使用。

- **删除文档**（`pair delete <id>... --base <h>...` 与 MCP `delete`）：删除文档文件、总览草图与 `artifacts/<id>/` 目录（目录中没有被引用的草图文件一并删除），由常驻进程执行，保持 `.pair/` 只经 `pair` 写入。一次可删除多篇，任一篇不满足以下条件时一篇也不删：
  - 每篇都携带 `pair show` 输出的 `base`，且等于文档与草图当前内容的哈希；读取之后被改动过时拒绝，提示重新 `show`。无法解析的文档同样适用，`base` 为整文件哈希。
  - 没有等待中的请求涉及这些文档：`review` 的目标，`ask` 的 `targets` 与正文中的引用。涉及时拒绝并列出请求，开发者回应或取消后再删；删除会让审阅的判定失去对象。
  - 删除范围之外的文档不再引用这些文档；引用时拒绝并列出 `文件:行`。互相引用的文档写进同一条命令一起删除，范围内部的引用不算。
  - 针对这些文档、还没有送出的意见放行并保留：意见带有写下时的位置与原文，仍可整理送出；输出列出每篇文档未送出的意见数。
  - 删除记入改动记录（`Change.deleted`），各部分只有改动前的原文。`--base` 个数与文档个数不一致时按用法错误处理。

### 4.4 确认与人工编辑

写入 `confirmed_hash` 的途径均为直接写回文件的同步操作，不进入任何队列：

- **确认**（`pair confirm <id[#sec]>` 与工作台「确认」）：清空区块的 `pending`（即接受其全部待核对条目，内容保留在正文中），并将 `confirmed_hash` 设为区块全文哈希；省略 `#sec` 时确认文档的全部区块。成功后输出新 `base`。
- **工作台就地编辑**（RPC `Edit`，工作台「保存并确认」）：输入格式与 `update` 相同，携带读取时的 `base` 并走同一套三路合并；编辑的目标区块（`id#sec`，即使正文未变化）以及正文发生变化的区块均清空 `pending`、写入新的 `confirmed_hash` 并缓存确认原文。同区块冲突时拒绝写入，工作台给出冲突提示并支持复制当前内容后载入最新版本，不覆盖他人写入。
- **条目操作**（RPC `EditPoint`，仅工作台）：以 `id#sec` 加条目哈希定位条目，哈希即内容地址，无需 `base`；条目已变化而找不到时拒绝并提示重新载入。五种操作：
  - **接受**：把该待核对条目移出 `pending`，正文字节不变；
  - **移除**：从正文删除该条目所占的行（连同其后紧邻的空行）；
  - **改值**：把条目自身文字中第 n 个可改的值替换为新值，同时提交旧值供校验；新值不得为空，不得包含换行、花括号或反斜杠，不得以 `#` 开头或包含 `=`。改值即接受：该条目或包含它的最近一个待核对条目移出 `pending`。
  - **改文字**：把条目自身的文字（不含列表标记、编号与下级条目）整体替换为新文字，可以多行但不能含空行，续行按条目的缩进写回。改文字后区块的条目结构（条目的数量、层级与种类）必须不变，否则拒绝并提示改用区块编辑。改文字即接受，规则与改值相同。
  - **移动**：把条目移到同一层的另一个位置（`to` 为移动后在同一层中的下标），只能在相邻的同种条目之间移动：同一列表中的列表项，或同一表格中的行。有序列表的序号留在原位，内容随条目移动。移动不改变任何条目的哈希，只有包含被移动条目的上级条目哈希随内容更新后继续待核对。
  - 操作前区块为已确认时，操作后按新的区块哈希刷新 `confirmed_hash` 并缓存确认原文；操作前区块为待核对时不动 `confirmed_hash`（其余未核对的改动仍需确认区块）。包含被操作条目的其他待核对条目，哈希随内容更新后继续待核对。
- **草图文字**（RPC `EditSketch`，仅工作台）：以单元的位置（`id#sec` 或 `id#sec/sub`）、文字的序号与旧文字定位草图中的一段文字，把它替换为新文字，只写草图文件，文档的字节与区块状态都不变。文字的序号按 `<sketch>` 内去掉 `<script>` 与 `<style>` 后的非空白文字顺序计算，与预设给元素的 `sk-text` 序号一致；旧文字不一致或新文字为空时拒绝；新文字中的 `&` 与 `<` 写成字符实体。草图有冲突标记或未解决的合并冲突时拒绝。写入后刷新整文件基准哈希。
- **撤销**（RPC `Undo`，仅工作台）：确认、就地编辑、条目操作与草图文字的写入都返回写入前的基准哈希 `previous`。`Undo {doc_id, base, previous}` 把文档与草图恢复到 `previous` 的快照，包括确认状态；文档的当前基准哈希不等于那次写入返回的 `base` 时拒绝，不覆盖之后的任何改动。新建与删除文档不能撤销。
- **`update --baseline`**：见 4.3 节。
- **外部编辑器直接修改 `.pair/*.md`**：文件监听无法区分人工修改与 Agent 写入，外部改动区块一律标记为待核对，可在工作台确认或执行 `pair confirm`。文件监听回调中绝不写入 `.pair/*.md`。

### 4.5 阻塞交互

`ask` 与 `review` 为会话级阻塞请求，存储于所属项目的运行态 SQLite，不写入工作区。多个会话同时等待时各自按请求 ID 独立阻塞，互不干扰；不同项目的请求互不可见。

- **请求 ID 与会话**：请求 ID 格式为 `r-<n>`（项目内的 SQLite 自增序号），只在项目内唯一，跨项目引用请求时必须带项目 ID。每个请求记录发起会话：`pair mcp` 读取宿主注入的 `CLAUDE_CODE_SESSION_ID`，未设置时取 `mcp-<pid>`，宿主名取 MCP `initialize` 中的 `clientInfo.name`；CLI 读取 `--session`，未传入时取 `PAIR_SESSION_ID`，宿主名记为 `cli`。会话仅作为请求标签，不单独建表，也无需注册或绑定。
- **状态流转**：`pending` → `answered`（开发者选择方案、发送自定义回复或完成审阅）| `skipped`（仅 `ask`：使用默认方案或暂不决定）| `cancelled`（取消）。终态请求保留于数据库中，工作台的待办页默认展示 `pending` 并可展开近期已结束记录；每次状态变化均推送 `request_changed`。
- **取消机制**：MCP 侧等待被宿主取消（例如按 Esc）或 `pair mcp` 与常驻进程连接断开时，对应的 `pending` 请求标为 `cancelled`；CLI 因 `--timeout` 返回时请求保持 `pending`，供 `pair wait` 续等。开发者可在工作台通过 `Respond` 取消任意 `pending` 请求（含 `review`），避免异常残留。
- **创建与等待**：`Ask` 与 `Review` RPC 校验并创建请求后立即返回请求 ID，阻塞发生在 `Wait`。MCP 的 `ask` 与 `review` 工具在内部先创建再等待，直到开发者回应后返回。
- **CLI 等待**：`pair ask` 与 `pair review` 同样先创建再等待，单次等待默认取 `ask_wait_timeout_secs`，可通过 `--timeout` 覆盖。超时后以退出码 0 返回「仍在等待开发者回应」及续等命令 `pair wait <request-id>`，请求保持 `pending`；开发者在此期间提交的回应由下一次 `wait` 立即取回。
- **`ask` 校验**：标题非空；正文按文档引擎解析，必须包含 `compare` 块，可包含 Mermaid 时序图与 `scenarios` 块；正文中的引用（`@module` 或 `@module#sec`）必须可解析；`targets`（不带 `@` 的 `module#sec`）与 `default_option` 均可省略，以兼容尚无模块文档的早期阶段，非空时 `targets` 必须可解析且 `default_option` 必须为 `compare` 块中的方案 ID。方案之间不互斥时，`multiple` 为真，开发者可以同时选择多个方案。CLI 输入为带 Frontmatter 的 Markdown（`title`、`targets`、`default_option`、`multiple`），MCP 输入为同名参数加 `body`。
- **`ask` 回应**：开发者可在三种方式中任选其一——选择方案（可附备注）、发送自定义回复、选择「使用默认方案」或「暂不决定」。所选方案必须都在卡片中，`multiple` 为假时只能选一个。返回给 Agent 的结果包含状态、所选方案的 ID 与标题（按卡片中的顺序）、备注、自定义回复、`default_option` 与 `targets`；「下一步」：已回应时按开发者结论继续执行；选择使用默认方案时按 `default_option` 继续执行；无默认方案时跳过表示「暂不决定」，Agent 暂不就此取舍做决定并继续推进无关工作；被取消时如实告知开发者未收到回应。
- **`review` 范围**：`targets` 至少包含一项，可为文档 ID 或 `id#sec`，文档 ID 表示整篇文档。创建时记录各文档的整文件基准哈希与各目标区块原文作为审阅起点。审阅期间接受条目计为确认类操作，移除条目与改值计为编辑，差异随结果返回。
- **`review` 回应**：审阅视图聚焦展示目标中的改动区块（待核对区块）并高亮待核对条目。开发者可以逐个区块确认、就地编辑与写意见，另可填写总体意见，最后以一次提交结束审阅：
  - **没有意见时**，提交即确认审阅范围内全部待核对的区块。`RespondRequest.confirm` 带上开发者看到的每个区块与哈希，有任一区块的内容已不是那一版时拒绝整个回应，一个区块也不确认。
  - **有意见时**，提交只送达意见，不确认其余区块。`RespondRequest.note_ids` 是审阅范围内未送出的意见，包括审阅开始之前写下的；有意见已被删除或送达时拒绝整个回应。意见在请求结束的同一事务中标为「已送达」。
  - 返回结果包含各区块的判定与差异、总体意见、意见列表（位置、原文与意见）与各文档的最新 `base`；「下一步」：存在意见时按意见修改并以最新 `base` 调用 `update`。
- **审阅的判定**：每个目标区块按先后取第一个成立的判定：
  - `noted`：区块上附了意见；内容同时有变化时附带差异。
  - `edited`：内容相对审阅起点有变化，附带差异。
  - `pending`：回应时仍待核对或带待核对条目。
  - `confirmed`：审阅起点时待核对或带待核对条目，回应时已确认且没有待核对条目。
  - `untouched`：其余情况。
- **请求不随分支隔离**：请求记录发起时的分支名供工作台展示；切换分支不影响等待中的请求。

### 4.6 CLI 与 MCP 工具清单

CLI（面向 Agent 的命令输出遵循设计文档 7.1 节：成功附带「下一步」，失败附带「修复操作」；`--json` 输出结构化 JSON）。除 `serve` 与 `project` 外，命令都作用于当前目录所在的项目：

```text
pair init                                           # 初始化 .pair/、config.toml、.gitattributes，注册合并驱动并输出轻迁移指引
pair serve [--open] [--stop]                        # 确保常驻进程运行并输出工作台地址 / 停止常驻进程，可在任意目录执行
pair project add [<dir>]                            # 登记目录所在的工作树（默认当前目录）
pair project remove [<dir>|<id>]                    # 取消登记，不改动工作树中的文件
pair project list                                   # 列出已登记的项目
pair status                                         # 当前项目的文档概况、待核对计数与等待中的请求
pair list [modules|flows]
pair show <id[#sec]> [--sketch] [--overview]        # 原文 + 区块状态标注 + 整文件基准哈希；--sketch 与 --overview 只输出草图源码
pair lookup <path...>
pair check [--strict] [--diff [<base-ref>]]
pair update <id[#sec]> [--file <f>] [--base <h>] [--kind module|flow] [--baseline] [--sketch [<key>=]<f>]... [--overview <f>] [--session <id>]
pair delete <id>... --base <h>... [--session <id>]  # 删除文档及其全部草图，--base 按文档的顺序重复
pair export [<id>...] [--out <dir>]                 # 导出适合阅读的 Markdown，不读取草图
pair ask [--file <f>] [--session <id>] [--timeout <s>]
pair review <id[#sec]>... [--title <t>] [--message <m>] [--session <id>] [--timeout <s>]
pair wait <request-id> [--timeout <s>]
pair confirm <id[#sec]>
pair mcp                                            # stdio MCP 服务，供宿主启动
pair watch --jsonl [--since <seq>]                  # 当前项目的实时事件流
pair hook before-tool                               # 宿主 PreToolUse Hook
pair merge-driver [--virtual --marker-size <n>] <base> <ours> <theirs>
pair merge-driver --sketch <base> <ours> <theirs> [<path>]
```

- **CLI 输出细节**：`--json` 输出响应的 protojson，再经 `encoding/json` 规整，保证空白稳定；`init` 只输出文本，不支持 `--json`。常驻进程返回的业务错误只输出其 Message，不带 Connect 错误码前缀。CLI 侧的用法错误（参数解析与执行阶段）统一输出「用法错误：原因」「用法：命令行」与「执行 `pair <命令> --help` 查看完整说明」三行，cobra 的英文报错改写为中文。
- **正文输入**：`update` 与 `ask` 优先读取 `--file`；未指定时读取 stdin，stdin 是终端、为空或只有空白时按用法错误处理，`--file` 读取失败时提示相对路径按当前目录解析。
- **全局参数**：只有 `--json` 与 `--session`；`--session` 默认读取 `PAIR_SESSION_ID`，作为 `ask`、`review` 请求与 `update`、`delete` 写入上的会话标签。

MCP 工具（服务名 `pair`，宿主按自身规则加前缀；作用于 `pair mcp` 启动目录所在的项目；每个工具仅返回文本内容，与等价 CLI 子命令输出一致；不附 `structuredContent`，因为 Claude Code 存在该字段时仅将 JSON 传给模型）：

- `status`、`list {kind?}`、`show {target, sketch?, overview?}`、`lookup {paths}`：读取。
- `update {target, content?, base?, kind?, baseline?, sketch?, sketches?, overview?}`：写入。`sketch` 是目标区块自己的草图源码，`sketches` 是键到草图源码的映射，与 CLI 的 `--sketch` 同义；`overview` 与 `--overview` 同义。
- `delete {docs: [{id, base}]}`：删除文档及其全部草图，见 4.3 节「删除文档」。
- `ask {title, body, targets, default_option, multiple}`：阻塞决策，见 4.5 节。
- `review {targets, title?, message?}`：阻塞审阅，见 4.5 节。

### 4.7 RPC 契约

`proto/pair/v1/pair.proto` 定义两个服务。

`DaemonService` 是常驻进程自身的接口，与项目无关：

- **进程**：`Ping`（返回版本、构建指纹、PID、工作台端口与启动时间）、`Shutdown`。
- **项目登记**：`OpenProject {dir}`（定位目录所在的工作树并打开其项目，尚未登记时登记；`dir` 为绝对路径，可用 `~` 表示主目录；`init` 为真时先执行与 `pair init` 相同的初始化，已有的配置保留）、`ListProjects`、`RemoveProject {id}`。`Project {id, root, name, added_at, error}`，`error` 非空表示项目当前无法打开；分支与各项计数由各项目的 `Status` 提供。
- **访问设置**：`GetSettings`、`UpdateSettings {host, auth}`（`host` 为空时取 `127.0.0.1`）返回 `Settings {host, auth, authenticated, urls}`：`authenticated` 为实际是否认证，`urls` 为其他设备可用的地址（只监听回环地址时为空；监听 `0.0.0.0` 或 `::` 时列出各网卡的地址，跳过点对点网卡与链路本地地址）。`UpdateSettingsResponse` 另带 `redirect`，见 4.1 节。`IssueLogin` 签发一次性登录令牌，未开启认证时返回 `FailedPrecondition`。
- **路径补全**：`ListDirs {prefix}` 按路径前缀列出目录，供工作台「添加项目」使用：`prefix` 以分隔符结尾时列出该目录的子目录，否则列出父目录中名称以末段开头（不区分大小写）的目录；隐藏目录只在末段以 `.` 开头时列出，最多返回 50 项。`Dir {path, name, initialized}`，`initialized` 表示目录下已有 `.pair/`。

`PairService` 是单个项目内的接口，每个请求消息都带 `project` 字段（下文省略），包含以下 RPC：

- **工作区与文档**：`Status`、`ListDocs`、`GetDoc`、`Show`、`Lookup`、`Search`、`Check`、`SectionDiff`（返回确认原文与当前原文，供工作台按需切换字词差异）、`Export`（`ids` 为空时导出全部文档，返回每篇文档的 Markdown）。`GetDoc` 给出文档引用的每张草图：文件路径、源码、是否有未解决的合并冲突与是否含冲突标记；草图引用块带上对应的草图文件路径。`Search` 在前言区与各区块中查找全部关键词都出现的一行，匹配开发者看到的文字（去掉编号、花括号、反引号与加粗），不区分大小写；每个区块只给出第一处，标题匹配时不再查正文，最多返回 50 个区块。
- **写入**：`Update`（Agent）、`Delete`（Agent 删除文档；`workbench` 为真时是工作台删除，不记入改动）、`Edit`（工作台）、`EditPoint`（工作台条目操作）、`EditSketch`（工作台改写草图文字）、`SetGroup`（工作台移动文档的分组，只写 Frontmatter）、`Confirm`、`Undo`（撤销工作台的一次写入，见 4.4 节）。
- **意见队列**：`AddNote`、`EditNote`、`DeleteNote`、`ListNotes`、`DeliverNotes`，见 4.13 节。
- **活动**：`ListChanges`（Agent 最近的改动）、`ListSessions`（正在工作的会话），见 4.13 节。
- **阻塞交互**：`Ask`、`Review`、`Wait`、`Respond`（工作台回应）、`ListRequests`。
- **宿主**：`Hook`（仅 `before-tool`）。

主要消息结构：

- `DocKind` 仅含 `MODULE`、`FLOW`；`SectionStatus` 仅含 `CONFIRMED`、`PENDING`；`DocSummary.refs` 为这篇文档引用的其他文档 ID；`DocSummary` 计数包括 `section_count`、`pending_count`、`point_count`（已确认区块内的待核对条目数，待核对区块中的条目随区块核对，不单独计数）、`workaround_count`。`Section.points` 为条目树：`Point {hash, pending, marker, block, children}`，`marker` 为列表项的标记（无序为 `•`，有序为 `1.` 形式，非列表项为空），`block` 为条目自身的内容块。
- `UpdateRequest {target, content, base, kind, baseline, sketches, overview, session}` → `UpdateResponse {doc_id, path, base, created, changed, diff}`。
- `EditRequest {target, content, base, kind}` → `EditResponse {doc_id, base, previous}`，`previous` 是写入前的基准哈希，新建文档时为空；`kind` 为 `module | flow`，非空时目标文档不存在则以 `content` 新建，供工作台新建文档；`EditPointRequest {target, point, op, index, old_value, value, text, to}` → `EditPointResponse {doc_id, base, previous}`，`op` 为 `ACCEPT | REMOVE | SET_VALUE | SET_TEXT | MOVE`；`EditSketchRequest {target, index, old_text, text}` → `EditSketchResponse {doc_id, base, previous}`；`SetGroupRequest {doc_id, group}` → `SetGroupResponse {doc_id, base, previous}`，`group` 为空时移出分组；`ConfirmRequest {target}` → `ConfirmResponse {doc_id, sections, base, previous}`；`UndoRequest {doc_id, base, previous}` → `UndoResponse {doc_id, base}`。
- `SearchRequest {query}` → `SearchResponse {hits}`，`SearchHit {doc_id, kind, doc_title, section_id, section_title, text}`：落在前言区时 `section_id` 为空，只匹配到区块标题时 `text` 为空。
- `StatusResponse {root, branch, docs, pending_count, point_count, waiting, error_count, warning_count, ui_url, last_seq}`，其中 `waiting` 为等待中的请求数，`ui_url` 是项目在工作台中的地址（不含令牌），`last_seq` 为项目当前最新的事件序号。
- `SessionRef {id, client, cwd}`。
- `Interaction {id, kind, state, session, branch, title, created_at, closed_at, ask, review, answer}`：`kind` 为 `ASK | REVIEW`，`state` 为 `PENDING | ANSWERED | SKIPPED | CANCELLED`。
- `AskCard {body, blocks, targets, options, default_option, multiple}`，`options` 为 `compare` 块的方案列表（复用 `BlockItem`）；`ReviewSpec {message, targets, sections}`，`sections` 为审阅起点的区块快照（`target`、原文、状态与待核对条目数 `point_count`）。
- `Answer {picks, note, reply, comment, sections, bases, notes}`：`picks` 为 `Pick {id, title}` 列表；`sections` 为 `ReviewOutcome {target, outcome, diff}`，`outcome` 为 `confirmed | edited | noted | pending | untouched`；`notes` 为随审阅送达的 `Note` 列表；`bases` 为 `DocBase {doc_id, base}` 列表。
- `AskRequest {session, title, body, targets, default_option, multiple}` → `AskResponse {request}`；`ReviewRequest {session, title, message, targets}` → `ReviewResponse {request}`；`WaitRequest {id, timeout_secs, cancel_on_disconnect}`（`timeout_secs` 为 0 表示不限时；`cancel_on_disconnect` 为真时调用方断开即取消请求，供 `pair mcp` 使用）→ `WaitResponse {request}`；`RespondRequest {id, picks, note, reply, skip, cancel, comment, note_ids, confirm}` → `RespondResponse {request}`，`cancel` 用于开发者取消请求，`confirm` 为 `SectionHash {target, hash}` 列表；`ListRequestsRequest {include_closed}` → `ListRequestsResponse {requests}`。
- `Note {id, state, place, text, method, created_at, updated_at, delivered_at}`：`id` 为 `n-<n>`，`state` 为 `QUEUED | DELIVERED`，`method` 为送出方式 `COPY | REVIEW`；`NotePlace {doc, kind, doc_title, section, section_title, point, quote, num, sketch, sketch_key, sketch_title}` 是写意见时的位置快照。`AddNoteRequest {target, point, sketch, num, text}` → `Note`；`ListNotesResponse {notes, text, text_ids}`，`text` 是全部未送出意见整理成的文字，`text_ids` 是其中的意见 ID；`DeliverNotesRequest {ids, method}`。
- `Change {id, doc_id, kind, doc_title, target, session, at, created, parts, deleted}`：`id` 为 `c-<n>`，`parts` 为 `ChangePart {kind, id, title, before, after}`，`kind` 为 `SECTION | PREAMBLE | SKETCH`；`ListChangesRequest {limit}`。`SessionActivity {session, last_at, docs, waiting}`。
- `HookRequest {event, payload}`，`event` 仅接受 `before-tool`；`HookResponse {output}`。
- `Event {seq, type, at, branch, ids, project}`，`type` 见 4.1 节；`seq` 在项目内递增，`projects_changed` 不带 `seq` 与 `project`。

### 4.8 运行态存储与迁移

- 每个项目的 `$GIT_DIR/pair/` 下存放：`pair.db`（SQLite，WAL 模式）、`bases/`、`confirmed/` 与 `daemon.lock`（工作树级文件锁，见 4.1 节）。项目解耦没有改动表结构。
- 用户级目录 `$PAIR_HOME` 下存放与项目无关的文件：`daemon.json`、`daemon.lock`、`daemon.log`、`projects.json` 与 `sessions.json`，均为 JSON 或纯文本，不使用数据库。
- 已有两条迁移保持不变，追加第 3 条：

  ```sql
  -- 先删除旧版运行态表并清空 events; AUTOINCREMENT 保证序号继续递增, Last-Event-ID 补发不会回退.
  CREATE TABLE requests (
  	seq INTEGER PRIMARY KEY AUTOINCREMENT,
  	kind TEXT NOT NULL,          -- ask | review
  	state TEXT NOT NULL,         -- pending | answered | skipped | cancelled
  	session_id TEXT NOT NULL,
  	client TEXT NOT NULL,
  	cwd TEXT NOT NULL,
  	branch TEXT NOT NULL,
  	title TEXT NOT NULL,
  	spec TEXT NOT NULL,          -- JSON: AskCard 或 ReviewSpec
  	answer TEXT NOT NULL DEFAULT 'null',
  	created_at INTEGER NOT NULL,
  	closed_at INTEGER NOT NULL DEFAULT 0
  );
  CREATE INDEX requests_open ON requests (state) WHERE state = 'pending';
  ```

- 第 4 条迁移新增意见队列与改动记录：

  ```sql
  CREATE TABLE notes (
  	seq INTEGER PRIMARY KEY AUTOINCREMENT,
  	state TEXT NOT NULL,         -- queued | delivered
  	place TEXT NOT NULL,         -- JSON: NotePlace
  	text TEXT NOT NULL,
  	method TEXT NOT NULL DEFAULT '',
  	created_at INTEGER NOT NULL,
  	updated_at INTEGER NOT NULL,
  	delivered_at INTEGER NOT NULL DEFAULT 0
  );
  CREATE TABLE changes (
  	seq INTEGER PRIMARY KEY AUTOINCREMENT,
  	session_id TEXT NOT NULL,
  	data TEXT NOT NULL,          -- JSON: Change
  	created_at INTEGER NOT NULL
  );
  CREATE INDEX changes_time ON changes (created_at);
  ```

- 第 5 条迁移把 `requests.answer` 中的 `pick` 与 `pickTitle` 改写为 `picks` 列表，已有的决策结论保留。
- 旧版运行态表整表删除而非删列（SQLite 的 `DROP COLUMN` 不允许删除带 `UNIQUE` 约束的列），旧数据全部丢弃。
- 等待者仅存于常驻进程内存中，不落库。
- **读取旧记录**：读取库中的请求与事件时忽略记录里已移除的字段，旧版本写入的记录仍可列出。

### 4.9 Web 工作台

- **形态**：一个工作台承载全部项目，地址固定，可长期打开。窗口宽度不小于 960px 时，左侧常驻侧栏，内容在其右侧居中；窄于 960px 时为窄屏伴随视图（设计宽度 400–520px，与终端或 IDE 并排常驻，不设最小宽度），单栏布局，侧栏收起为抽屉。不设右侧整栏。
- **静止时只有内容**：同一个状态在一屏里只说一次，操作在悬停或获得焦点时出现（触屏设备始终显示），细则比规则小而浅。待核对只以区块标题后的橙色圆点与数量表示，侧栏、目录与地图不重复；正文中的引用显示所指区块或文档的标题。新增界面元素前先确认它不是已有信息的重复。
- **侧栏**：macOS 源列表式的全部项目导航，与内容各自滚动，不随视图切换重建。
  - 底部固定「设置」。自上而下依次是「待办」（打开待办页，带全部项目中等待的请求数，展开后逐条列出等待中的请求，有多个项目时注明所属项目）与「项目」分组。「项目」分组的标题可点击收起，标题右侧的「+」添加项目；没有项目时分组内是「添加项目…」。加载项目列表期间显示占位行。
  - 每个项目一行：名称、等待回应的请求数与行尾的展开箭头，点击进入项目总览，悬停显示路径；同名项目在名称后带上所在目录。无法打开的项目图标标红，悬停显示原因，不可展开。
  - 展开的项目按分组列出文档，没有任何分组时按「流程」与「模块」列出；分组名称可以点击收起，右键菜单提供「重命名分组…」；文档标题与项目名称对齐，不带图标与提示点；项目收起时由项目行显示提示点。文档取自项目的状态概况；项目内的总览、改动与意见由内容区的分段控件切换，侧栏不重复。
  - 项目第一次成为当前项目时展开，此后保持用户的选择；离开项目不收起，切换项目时侧栏里的行不移位。
  - 当前视图对应的行以强调色底标出，只换底色与图标颜色，不改字重；所在文档或请求的行可见时标出该行，否则标出项目行。选中的行自动滚入可见范围。
  - 每行都是链接，⌘ 点击在新标签页打开。行有右键菜单：打开、在新标签页中打开；项目另有展开或收起、复制路径与移除项目，文档另有复制引用（`@<文档 ID>`）。项目行悬停时行尾显示「…」按钮，打开同一菜单；键盘上 Shift+F10 打开所在行的菜单。移除项目需在菜单中再选一次「确认移除」，移除当前项目后回到待办页。菜单打开期间所属的行保持高亮。
  - 键盘：整个列表只占一个 Tab 停靠点，落在获得焦点或当前选中的行上；↑↓ 在行间移动，Home 与 End 移到首行与末行；可展开的行（「待办」、项目、「项目」分组标题）上 → 展开、已展开时进入第一个子行，← 收起、在子行上回到所属的行。展开箭头与「…」只供指针使用，不占 Tab 停靠点。
  - 宽窗口下拖拽侧栏右缘调整宽度（200–420px，拖拽时上限还为内容区留出 560px），双击右缘恢复默认的 260px，分隔条获得焦点后 ←→ 也可调整；拖过最小宽度再往左收起侧栏，同一次拖拽中拖回右侧重新显示，收起后再次显示仍是拖拽前的宽度。
  - 侧栏开关与 ⌃⌘S 切换侧栏，开关固定在窗口左上角，侧栏显示与隐藏时位置不变。宽窗口下侧栏的显示与否、宽度以及各项目与分组的展开状态保存在浏览器本地，跨会话保留；窄窗口下侧栏从左侧滑出，宽 260px，进入任一视图后收起。
- **顶栏**：左侧为侧栏开关与切换器（⌘K）：切换器按钮显示当前项目与文档，浮层依次列出等待回应的请求、当前项目按「模块」与「流程」分组的文档（包含待核对内容的文档带提示点）与全部项目；输入文字时另列「正文」中的匹配，在项目中只查当前项目，不在项目中时查全部项目，选中后打开文档、定位到区块并展开其中的条目；输入像路径的文字（含 `/` 或 `.` 且不含空格）时另列「覆盖该路径的模块」，与 `pair lookup` 相同。右侧为「待办」入口，展示全部项目中等待的请求数。请求视图中，顶栏右侧显示当前请求在待回应列表中的位置（如「2 / 5」，窄窗口下省略）与上下箭头，⌥⌘↑ 与 ⌥⌘↓ 切换到前一个与后一个待回应请求，顺序与侧栏的待回应列表一致；在其他视图按 ⌥⌘↓ 打开第一个待回应请求。当前请求回应后离开列表时，⌥⌘↓ 打开补到它原来位置上的请求。侧栏常驻时开关移到侧栏顶部，顶栏不再显示「待办」入口。连接断开时顶栏下方展开一行状态提示，附带可一键复制的 `pair serve --open`。
- **待办**：工作台的首页，汇总全部项目中需要开发者处理的内容。
  - 「等待回应」列出等待中的请求，等得最久的在前。每行显示标题、类型（「决策」或「审阅」）、项目、宿主、会话与已等待时长，悬停可取消。
  - 其后按项目列出有待核对内容的文档与待核对的处数，待核对条目与待核对区块各算一处。
  - 底部的「最近结束」默认收起，展开后列出全部项目中最近结束的 8 个请求。
  - 没有待办时显示「暂无待办」，没有项目时显示「添加项目…」。
- **待回应的顺序**：待办页、侧栏、切换器与上下切换都用同一顺序，等得最久的在前。开发者回应一个请求后，工作台自动打开下一个待回应请求，并提示「已回应」附「查看」；没有下一个时留在当前请求，显示结论。
- **设置**：`#/settings`，「工作台访问」一组设置监听范围（「仅本机」「所有网络」「指定地址」）与「需要登录」，「应用」后立即生效；其他设备可以访问时「需要登录」始终开启且不可关闭。开启认证时列出「登录链接」：每个可用地址一行，「复制登录链接」复制附带一次性令牌的地址（10 分钟内有效，只能使用一次），供其他浏览器或设备打开。底部显示常驻进程的版本、PID、端口与已运行时长。
- **添加项目**：「前往文件夹」式浮层。输入路径时逐级列出匹配的目录，已初始化的目录带标记；`⇥` 进入选中的目录；`↩` 添加输入的路径，用方向键或指针选中列表中的目录后，`↩` 添加该目录（未初始化的目录则进入）；`⌘↩` 始终添加输入的路径。既非绝对路径也不以 `~` 开头的输入按主目录下的相对路径处理。添加成功后进入该项目，失败时在浮层内显示原因与修复操作；工作树尚未初始化时改为提供「初始化并添加」，与 `pair init` 相同。
- **新请求提示**：任一项目出现新的等待请求时弹出通知，带项目名与标题，可一键打开；页面标题带等待数。
- **决策视图（`ask`）**：展示标题、富渲染的上下文正文（Mermaid 时序图、`scenarios` 块、`@module#sec` 引用）与方案卡片（窄屏纵向堆叠），默认方案带「默认」标记；`multiple` 为真时方案卡片可以同时选中多个，按钮显示「选择」与所选数量；底部提供备注输入、「确认选择」/「选择「方案」」/「发送回复」、「自定义回复」以及「使用默认方案」/「暂不决定」。
- **审阅视图（`review`）**：Agent 的说明置顶，聚焦展示改动区块并高亮待核对条目；区块与文档视图中的呈现和操作相同，支持确认、就地编辑、条目操作与写意见；底部提供总体意见输入与一个提交按钮：有意见时为「提交意见」加意见数，没有意见而有待核对区块时为「确认并通过」加区块数，其余为「通过审阅」，行为见 4.5 节。审阅结束后显示总体意见、意见与各区块的判定。
- **快捷键与草稿**：决策与审阅视图中 ⌘↩ 在页面任意位置提交；⌘Z 撤销工作台最近一次写入（见 4.4 节），焦点在输入框中时撤销输入。没有提交的备注、回复、总体意见与意见保存在本标签页中，离开页面、关闭浮层或刷新后仍在，提交后清除。
- **文档视图**：区块始终以富视觉组件渲染（时序图画布、`compare` 对比卡、`scenarios` 标签栏、`workaround` 状态卡、草图）；待核对区块与待核对条目轻高亮；
- **大纲**：区块正文按条目树渲染。有下级的条目可展开或折叠：小节标题与表格默认展开，列表项默认折叠并在行尾显示下级数量，内部含待核对条目时展开；从地址、引用或搜索定位到区块时，区块中的条目全部展开。待核对条目左侧以橙色竖线标出，「移除」与「接受」始终显示：文字条目跟在文字之后，图、表格、带类型的块与窄窗口下的文字条目放在内容下方。条目自身文字中可改的值可点击原地修改，回车保存，Esc 取消。「待核对」筛选下只显示待核对条目及其上级。
  - 悬停在条目上时，文字之后出现「写意见」与「改写」（小节标题没有「改写」，草图的写意见入口在标题栏）；没有悬停能力的设备上始终显示。「改写」把条目自身的文字换成输入框，编号不在输入框里；回车或失焦保存，⇧↩ 换行，Esc 取消。
  - 可以移动的条目（同一列表或表格中有相邻的同种条目）悬停时左侧出现拖动把手，拖动时在放下位置显示指示线，只能放在可以移动到的位置。「待核对」筛选下不提供拖动。
  - 区块标题栏在「编辑」之前有「写意见」，意见落在整个区块上。
  - 未送出的意见显示在所在的条目下方，落在整个区块或草图上的意见显示在区块标题下方；点击可改写，悬停时可删除。
顶部吸附的分段控件在「全部」「待核对」「过渡项」间切换筛选，文档无过渡项时不显示该项；字词差异仅在区块待核对且存在确认原文时可切换查看。
- **文档菜单**：文档视图分段控件右侧的「…」菜单提供「编辑源码」「复制为 Markdown」「下载为 Markdown」「复制引用」与「删除文档」。「删除文档」需在菜单中再选一次「确认删除」，与 `pair delete` 的拒绝条件相同，删除后回到项目页。没有区块的文档显示「暂无区块」与「编辑源码」。
- **编辑源码**：整篇文档的源码替换区块列表，「保存并确认」调用 `Edit`，改动的区块标记为已确认；冲突处理与就地编辑相同。
- **就地编辑**：区块进入编辑态后显示 Markdown 源码编辑器，「保存并确认」调用 `Edit`（携带进入编辑时读取的 `base`，确认规则见 4.4 节）；发生冲突时在编辑器内提示，保留当前编辑并提供「复制当前内容」与「载入最新版本」。
- **项目页**：`#/p/<project>` 是进入项目的入口，也是 `pair serve` 与 `ui_url` 给出的地址。项目页的大标题下是「总览」「地图」「改动」「意见」「校验」五个分段，切换分段时页头不重建，「意见」带未送出的意见数，「校验」带错误与警告数；分段右侧的「…」菜单提供「新建文档…」「下载全部文档为 Markdown」与「复制路径」。
  - **校验**：与 `pair check` 相同的错误与警告，按文件分组，文件标题可进入对应文档，每行显示行号、说明与修复方式；没有问题时显示「没有发现问题」。
  - **新建文档**：浮层中选择「模块」或「流程」，填写标题与 ID，以只有 Frontmatter 与标题的骨架新建后进入该文档。
  - **总览**：「正在工作的会话」逐个列出会话的宿主、会话 ID、最近一次活动的时间、改动过的文档与等待中的请求；没有会话时不显示这一组。其下是核对进度（已确认的区块占全部区块的比例）与按分组列出的文档：标题与待核对数。项目没有文档时显示「复制给 Agent 的提示」与「新建文档…」。
  - **地图**：每个分组是一栏，栏中每篇文档一张卡片，引用是卡片之间的淡线；每行放几栏取显示得最大的一种，位置只取决于分组与文档的顺序，移动一篇文档时其余分组不动。「文档」与「区块」切换明细；悬停时相关的连线变为强调色并带箭头，其余连线隐去，无关的卡片变淡；点击列出区块与引用，双击打开，拖到另一个分组即改变分组。
  - **改动**：按天分组、按时间倒序列出 Agent 最近的改动，每行是时间、文档、新建标记、改动的区块与会话；展开后逐个区块、前言区与草图显示改动前后的按行差异。
  - **意见**：「未送出」与「已送达」两组。每条意见显示位置（可跳转）、写意见时的原文引用与意见；未送出的意见点击可改写，悬停时可删除。「复制」把全部未送出的意见整理成的文字写入剪贴板，随后把这些意见标为「已送达」。
  - 顶栏在文档与请求视图中显示当前项目未送出的意见数，点击进入「意见」页。
- **写意见**：在规则、区块与草图元素上写意见时，弹出的输入框上方显示意见的位置；⌘↩ 加入队列。加入后意见显示在原处。
- **路由**：`#/`（待办）、`#/settings`（设置）与项目内的 `#/p/<project>`（总览）、`#/p/<project>/map`、`#/p/<project>/changes`、`#/p/<project>/notes`、`#/p/<project>/check`、`#/p/<project>/doc/<kind>/<id>[/<sec>]`、`#/p/<project>/request/<id>`。项目未登记或无法打开时说明原因并提供返回待办页的入口。
- **草图**：草图在 `sandbox="allow-scripts"` 的 iframe 里运行，文档由工作台用 `srcdoc` 组装：内容安全策略、预设样式、草图原文与预设运行时。草图与外框只通过带 `pair: "sketch"` 的 `postMessage` 通信，消息与预设接口见 `preset/sketch.js` 开头的说明。工作台页面的响应头带 `Content-Security-Policy: frame-src 'none'`，草图把自己的 iframe 导航到别处时被拦截。
  - 外框的标题栏逐个列出状态与「并排」；没有声明状态时没有标题栏，草图的标题只用作 iframe 的名称。「写意见」「编辑文字」与「重置」悬停时浮在草图右上角，触屏设备上排在标题栏里。「重置」重新创建 iframe，草图从初始状态开始运行。草图中的编号悬停在草图上或规则指到它时才出现。
  - 「并排」时，草图把每个状态各画一份并停止计时；各状态放不下时改为上下排列。
  - 规则开头的 `(3)` 去掉文字，改画成圆形数字。开发者悬停在规则上时，草图里同号的元素描出强调色；开发者悬停在草图元素上时，同号的规则高亮。同号的元素不在当前状态时，草图临时切换到有它的状态，移开后恢复。内容宽度不小于 700px 时，带编号的规则排在草图右侧，草图在滚动时停在视口内，悬停的规则以引线指向元素的高度；更窄时规则接在草图下方。
  - 草图的脚本出错，或草图离开了自己的页面时，外框显示「草图出错」与错误信息，区块的其他部分照常显示；「重置」重新运行草图。
  - 草图文件中有冲突标记时，外框显示「草图有冲突」，不运行草图；草图文件有未解决的合并冲突而没有冲突标记时，外框照常运行工作树中 HEAD 的版本，并在标题栏下方说明。草图文件不存在时，外框显示「草图文件不存在」。
  - 区块里的每个 `###` 小节各自显示自己的草图，编号联动只在一个单元内生效。
  - 标题栏在「重置」之前有「写意见」与「编辑文字」。「写意见」进入点选模式，开发者点中草图里的元素后在旁边写意见，意见带上元素的编号，点中没有编号的地方时意见落在整张草图上；点选一次后退出点选模式。「编辑文字」进入编辑模式，只含一段文字的元素可以直接改写，回车或失焦写回草图文件，Esc 取消；编辑模式下 `after` 计时暂停，点击不切换状态。草图文件写回后草图重新加载，停在改写时所在的状态；写回失败时草图重新加载，去掉没有写进文件的文字。草图有未解决的合并冲突时没有「编辑文字」。
- **数据与事件**：项目内的查询都以项目 ID 为键；工作台只订阅一条全部项目的事件流，按事件所属项目失效对应查询，`projects_changed` 刷新项目列表。
  - 查询结果不按时间过期，窗口重新聚焦也不刷新，数据变化完全由事件驱动失效：`doc_changed` 失效所属项目的文档列表、状态概况、改动记录、会话活动、校验结果与源码反查，以及 `ids` 命中的文档与区块差异（`ids` 为空时视为全部命中）；`request_changed` 失效所属项目的请求列表、状态概况与会话活动；`branch_changed` 失效所属项目的全部查询；`note_changed` 失效意见队列；`projects_changed` 失效项目列表。
  - 视图所属的项目经上下文传给其中的查询与写操作，同一组件可以出现在不同项目的视图中。
  - 确认、就地编辑、条目操作与回应请求等写操作成功后立即使相关查询失效，不等待事件。写操作失败默认以浮层提示，就地编辑与添加项目的错误由各自的界面展示。
- **实现细节**：
  - 内容最大宽度 `68rem` 并水平居中，左右边距窄窗口下 16px、宽窗口下 24px，顶栏与视图共用同一条列边缘；切换视图时以短暂的淡入上移过渡，退场中的旧视图保持原有内容与所属项目，不随新地址变化。请求视图的底栏吸附在主区底部，请求视图不留底部空白。
  - 每次主动跳转递增序号，重复跳转到同一目标时文档视图再次滚动定位。草图载入后才有高度，定位后随版面变化重新对齐，直到开发者操作页面。
  - 就地编辑的源码编辑器在首次进入编辑态时加载，不拖慢首屏。
  - 字词差异按区块哈希缓存，区块哈希变化后重新获取。
  - Markdown 以 GFM 渲染并跳过 HTML。
  - 前端尚未构建时 `web/dist/` 中只有 `.gitkeep`，二进制照常编译。

### 4.10 校验

- **`check`**：校验 Frontmatter 字段、ID 与文件名一致、每个 `##` 均带锚点、文件级命名空间唯一、容器成对闭合、容器内子项唯一以及 `@module` 与 `@module#sec` 引用可解析；`sections` 中指向不存在区块的元数据报警告。`confirmed_hash` 与 `pending` 由常驻进程维护，`check` 不校验其取值。
- **新格式与草图的检查**：单元的四部分、带类型的块、编号与草图文件的检查见 [redesign_format.md](redesign_format.md) 5.5 节。其中单元缺少说明或规则、`####` 出现在 `compare` 与 `scenarios` 块外、`)` 为标记的有序列表、全角括号的编号与没有被引用的草图文件报警告，其余报错误。草图文件有未解决的 Git 合并冲突时，`check` 通过 `git ls-files -u` 找出并报错误。
- **`--strict`**：将警告视为错误。
- **`--diff`**：由 CI / PR 检查或开发者显式执行。不带参数时检查暂存区（`--cached`），带 `<base-ref>` 时检查 `<base-ref>...HEAD`；改动源码命中模块 `scope`（排除 `ignore_globs`）而对应模块文档未更新时报错，列出漏更新模块与修复命令。

### 4.11 宿主接入

本轮仅接入 Claude Code。插件包含以下内容：

- **`.mcp.json`**：注册 stdio MCP 服务 `pair`，启动命令为 `pair mcp`。
- **`hooks/hooks.json`**：仅保留 `PreToolUse` → `pair hook before-tool`，专用于禁止 `Edit` / `Write` / `MultiEdit` / `NotebookEdit` 直接写入 `.pair/**`，拒绝原因中给出 MCP `update` 工具与等价的 `pair update` 命令；其余情况不输出，交由宿主默认权限流程处理。
- **`skills/pair/SKILL.md`**：规范文档读写、写作规范与区块的组织方式（见 4.12 节）、把自行展开的内容写成下级条目、何时发起 `ask` 与 `review`，以及两层状态的约束力（已确认规则必须遵守，待核对细节非强制规则）。
- **失败处理**：拦截仅通过 JSON 输出表达，`pair hook` 永不以退出码 2 结束。不在已初始化工作树中时静默放行；其他失败以退出码 1 结束并将原因写入 stderr，宿主显示为非阻塞错误。
- **`pair hook` 的参数与定位**：关闭 cobra 的参数解析，参数在执行阶段自行校验，避免解析失败时以退出码 2 结束；优先按宿主 JSON 中的 `cwd` 定位工作树，无法解析时退回当前目录。
- **实测结论**（Claude Code 2.1.334，通过 `claude -p` 挂载记录全部消息的探针 stdio 服务）：
  - **进度令牌**：`tools/call` 的 `_meta` 始终携带 `progressToken`，`-p` 模式同样携带。
  - **自动转后台**：默认不转后台；设置 `CLAUDE_AUTO_BACKGROUND_TASKS=1` 后，超过 120 秒的调用会转为后台任务并继续运行，结果以任务通知送达；`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0` 可关闭自动转后台。
  - **空闲超时**：超过 `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT` 无响应且无进度通知时，宿主放弃调用并返回错误，不向服务发送 `notifications/cancelled`；每 10 秒发送一次进度通知时，60 秒调用可正常完成，说明进度通知会重置空闲计时。
  - **中断**：中断 `claude -p` 时工具结果为「用户不想继续」，服务不会收到 `notifications/cancelled`，宿主随即终止服务进程。
- **等待与取消实现**：
  - **心跳**：`pair mcp` 在 `ask` / `review` 阻塞等待期间，若请求携带进度令牌，每 15 秒发送一次进度通知以重置空闲超时。
  - **取消**：`pair mcp` 以 `WaitRequest.cancel_on_disconnect` 等待。工具调用上下文被取消（宿主发送 `notifications/cancelled`）或 `pair mcp` 进程退出时，`Wait` 连接断开，常驻进程将仍处于 `pending` 状态的请求标为 `cancelled`。若宿主既不发送取消也不结束进程，请求保持 `pending`，可由开发者在工作台手动取消。
  - **常驻进程退出**：常驻进程自身关闭导致的连接断开不视为取消；`pair mcp` 重新连接（必要时重新拉起常驻进程）后继续等待同一请求。
  - **转后台**：无需额外处理，调用在后台继续等待，回应仍送回原会话。

### 4.12 文档写作规范

`.pair/` 文档的读者是开发者，写作规范以 `SKILL.md` 为准，要点如下：

- 每条规则回答「什么情况下，谁会看到什么」。主语是开发者、Agent 或界面元素，主语不省略，不用「它」「其」指代。
- 函数名、接口名、错误码、字段名、哈希的处理过程不写进正文；命令、配置项、文件路径可以写。
- 条件只用「条件时，结果。」；一条只写一个条件和一个结果，多个条件用表格或拆成多条；全部适用只用「都」，例外单独写一条；一个动作只用一个词；不用比喻与自造词。
- 区块自上而下由说明、视图、规则、例外四部分组成，说明与规则必须有，一个区块最多一个视图。区块可以用 `###` 分成小节，每个小节各自由这四部分组成，各有最多一个视图。
- 视图按内容选择：界面与分出几条去向用草图，几种情况各对应一个结果用表格，一条直线的步骤用有序列表，只有一两条规则不用视图，开发者看不到的系统内部传递不写进文档。草图的画法、预设清单与脚本接口以 `SKILL.md` 为准；Mermaid 只保留时序图（`sequenceDiagram`）；文档里出现其他 Mermaid 图时，`pair check` 报警告 `legacy-diagram`，工作台把这些图按代码块显示。`pw-layout` 不再是组件，按普通代码块处理。
- 一篇文档对应开发者能感知的一件事，不按代码的包划分；一个行为只写在一处，其他文档引用这一处；区块按开发者遇到的先后排列。

### 4.13 意见、改动与会话活动

- **意见队列**：开发者在工作台写的意见存入项目运行态的 `notes` 表（见 4.8 节），不写入工作区，不随分支隔离，不出现在 `status` 与 `show` 的输出里。意见只有两种状态：「未送出」（`queued`）与「已送达」（`delivered`）。
  - **位置**：`AddNote` 的 `target` 为文档 ID、`id#sec` 或 `id#sec/sub`；`point` 为条目哈希，落在条目上；`sketch` 为真时落在 `target` 所在单元的草图上，`num` 为元素的编号，0 表示整张草图。位置在写意见时记下快照（文档与区块的标题、条目的原文、草图标题），之后文档改动也不影响意见的位置说明。位置无法解析或意见为空时拒绝。
  - **改写与删除**：只有未送出的意见可以改写或删除；已送达的意见拒绝。
  - **送出**：`ListNotes` 按写入的先后把全部未送出的意见整理成一段文字：开头说明意见数，逐条列出位置、原文引用与意见，最后附「下一步」。送出方式由 `NoteMethod` 区分：`COPY` 是工作台复制文字后以 `DeliverNotes {ids: text_ids, method: COPY}` 把这些意见标为已送达；`REVIEW` 是开发者提交审阅时，审阅范围内未送出的意见随回应返回给 Agent，见 4.5 节。已送达即结束，不需要 Agent 回执。
  - 每次增删改与送出都推送 `note_changed`。
- **改动记录**：Agent 的 `Update` 写入成功后，常驻进程比较写入前后的文档，把改动的前言区、区块（含删除的区块）与草图逐个记下改动前后的原文，存入 `changes` 表（Frontmatter 不记录），最多保留最近 1000 条。`Delete` 同样记录，`deleted` 为真，各部分只有改动前的原文，改动页标出「已删除」，各部分不再跳转到文档。工作台的就地编辑、条目操作、草图文字的改写、确认与撤销都不记录：改动页只回答「Agent 改了什么」。`ListChanges` 默认返回最近 100 条。记录失败只写日志，不影响这次写入。
- **会话**：`Update` 记录发起会话，规则与 `ask` 相同（见 4.5 节）：MCP 取宿主的会话 ID，CLI 取 `--session` 或 `PAIR_SESSION_ID`。`ListSessions` 把最近 30 分钟内写入过文档的会话与有等待中请求的会话列为正在工作，按会话 ID 区分，会话 ID 为空时按宿主与工作目录区分；每个会话带最近一次活动的时间、改动过的文档与等待中的请求，按最近活动倒序排列。只读取文档（`show`）的会话不算正在工作。
- **文档关系**：`ListDocs` 的每篇文档带 `refs`，为正文中引用的其他文档 ID；工作台据此算出「被引用」。

## 5. 验收标准

各阶段审查按以下清单逐条核对：

- `update` 与工作台编辑后，未改动区块与 Frontmatter 的字节完全一致，Git Diff 仅包含真正修改的行。
- 代码块与 HTML 注释中的 `##` 不会被识别为区块边界。
- `update` 忽略输入中的 `confirmed_hash`；已确认区块被 `update` 改动后保留原 `confirmed_hash` 并转为待核对，工作台可按需查看相对确认原文的字词差异。
- `update --baseline` 新增的区块直接标记为已确认。
- 更新已有文档漏传 `--base` 时拒绝写入，并按设计文档 7.1 节格式输出修复命令。
- 工作台编辑落盘后改动区块标记为已确认；`base` 过期且同区块冲突时拒绝写入，不覆盖他人修改。
- 两个会话同时发起 `ask`，开发者回应其中一个，仅对应会话解除阻塞，另一会话继续等待。
- MCP `ask` / `review` 阻塞至开发者回应后返回；CLI 等待超时后以退出码 0 返回续等命令，`pair wait` 可取回期间的回应。
- `review` 返回各区块的判定、意见、人工编辑差异与最新 `base`；审阅开始之前写在目标区块上的意见同样送达，送达后不再出现在未送出的意见中。
- 没有意见的审阅一次提交即确认全部待核对的区块；任一区块在开发者查看之后又有变化时，一个区块也不确认，请求继续等待。
- 工作台的确认、就地编辑、条目操作与草图文字的改写可以撤销，撤销后文档、草图与确认状态和写入前逐字节一致；之后又有改动时拒绝撤销。
- `multiple` 的决策可以选择多个方案，结果按卡片中的顺序列出；单选的决策收到多个方案时拒绝。
- 开发者连续回应多个请求时不需要返回列表；没有提交的输入在离开页面后仍在。
- ⌘K 可以按正文中的文字找到区块并定位。
- 新建阻塞请求触发系统桌面通知；通知不可用时不阻塞或影响请求。
- 文件监听回调中绝不写入 `.pair/*.md`。
- 合并驱动可自动合并 Frontmatter 邻行改动与不同区块改动，同区块冲突时写入冲突标记并以非零状态码退出。
- `check --diff` 在源码命中 `scope` 而模块文档未更新时报错并给出修复命令。
- `delete` 在 `base` 过期、有等待中的请求涉及目标文档或其他文档仍引用它们时一篇也不删；删除后文档与全部草图文件都不存在，未送出的意见保留。
- 只改动草图文件的 `update` 不改变区块与条目的确认状态；`--base` 过期且另一侧改了同一区块的文字或草图时拒绝写入。
- 两个分支都改了同一张草图时，Git 合并判为冲突，合并驱动输出选择一侧的修复命令，`check` 报出未解决的草图冲突。
- 草图在隔离的 iframe 里运行：草图读不到工作台的页面、Cookie 与存储，发起的请求与外部资源都被内容安全策略拦截。
- 草图的「动手试」「并排看」「重置」、`after` 定时切换、两个方向的编号联动、明暗外观、「草图出错」与「草图有冲突」在工作台中均可用；预设 `GET /preset/` 的访问规则与工作台接口相同。
- 开发者在规则、区块与草图元素上写的意见进入意见队列，在送出之前不出现在任何面向 Agent 的输出中；「复制」得到带位置的文字后，这些意见标为已送达，已送达的意见不能再改写或删除。
- 工作台改写条目文字、拖动调整条目顺序与改写草图文字后，未改动的区块与 Frontmatter 字节不变；改写草图文字不改变文档的字节与区块的确认状态；会改变区块结构的改写与越出同一列表或表格的移动被拒绝。
- 「改动」页按时间列出 Agent 的每次写入与各区块、草图的前后差异，工作台自己的写入不在其中；「总览」列出正在工作的会话与它们改动的文档。
- `pair export` 的结果不含 Frontmatter、锚点、编号、可改的值的花括号与草图引用，引用替换为被引用区块的标题。
- `before-tool` 禁止编辑工具直接写入 `.pair/**`，对其余调用不输出。
- 每个 `PAIR_HOME` 仅运行一个常驻进程，并发启动最终连接到同一个实例；同一工作树同一时刻只由一个常驻进程托管；单个项目的事件流断线重连凭 `Last-Event-ID` 补发错过的事件。
- 一个常驻进程同时托管多个项目：项目首次使用时自动登记，登记跨重启保留；两个项目的请求编号可以相同，回应其中一个只唤醒对应项目的会话；仍有等待中请求的项目拒绝移除；工作树被删除的项目带原因列出并可按 ID 移除。
- `pair serve` 可在任意目录执行；未初始化的工作树不拉起常驻进程。
- 默认配置下工作台地址固定，无需令牌即可访问；监听回环地址时非本机 `Host` 被拒绝，跨站 `Origin` 始终被拒绝。
- 开启认证后无令牌或无会话 Cookie 的工作台请求被拒绝，会话在常驻进程重启后仍然有效；监听非回环地址时认证始终开启。
- 在工作台中修改监听地址与认证后立即生效且写回配置，常驻进程不重启；发起修改的浏览器不失去访问；无法监听的地址被拒绝，原监听与配置不变。
- 开发者在终端中可做的事在工作台中均可完成：校验、导出、源码反查、新建、整篇编辑与删除文档、初始化并添加项目、修改访问设置。只有 Agent 与 Git 调用的 `ask`、`review`、`update`、`wait`、Hook、MCP、合并驱动，CI 用的 `check --diff`，面向脚本的 `pair watch` 与停止常驻进程的 `pair serve --stop` 不在工作台中。
- 工作台在 400px 宽度下可完整完成待办浏览、添加项目、决策、审阅与就地编辑。
- 所有面向模型的成功输出附带「下一步」，失败输出附带可直接执行的「修复操作」。

## 6. 并行开发约定

- 并行修改仅按互不重叠的包目录拆分，不使用 Git Worktree。
- 仅主会话执行 `go get`、`go mod tidy`、`buf generate` 与提交；子任务不修改 `go.mod`、`proto/` 与 `gen/`，若缺少依赖或契约字段，在汇报结果中提出。
- 审查任务只读，修复任务串行执行。
