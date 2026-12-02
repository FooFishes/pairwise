# Pairwise 开发计划

> 本文是 [产品与架构设计](pair_product_design.md) 与 [技术选型](tech_stack.md) 的落地计划，记录交付范围、分阶段顺序、包结构、设计文档未写明之处的补充约定与验收标准。补充约定即现行规则，实现改变规则时同步回写本文。

---

## 1. 交付范围

- 本轮交付：Go 单二进制 `pair`（全功能 CLI + 工作树常驻进程 + stdio MCP Server `pair mcp`）、内嵌的窄屏本地 Web 工作台、Git 合并驱动、Claude Code 插件（MCP 注册 + `.pair/` 写保护 Hook + `SKILL.md`）、CI 与 GoReleaser 配置。
- 后续阶段（本轮不做）：Desktop 桌面端、IDE 内嵌面板、OpenCode 插件。
- 支持 macOS、Linux 与 Windows，CI 在三个平台上运行全部检查与测试；仓库以 `.gitattributes` 固定 LF 检出，测试数据不受 `core.autocrlf` 影响。
- CI 与 GoReleaser / Homebrew tap 只提供配置文件，本地无法验证实际发布。

## 2. 阶段

每个阶段都是最终形态的纵向切片，不做过渡性 MVP，也不为旧形态保留兼容层：旧命令、旧 RPC、旧表与旧界面在对应步骤中直接删除。

- **已完成 · 重构前形态**：阶段 0 脚手架、A 文档引擎、B CLI 与常驻进程、C Web 工作台、D 会话与宿主接入。
- **已完成 · 文档重构**：三份文档落定新闭环、契约与验收标准。
- **已完成 · DX 重构实现**，按以下顺序落地，每步完成后全部测试通过再进入下一步：
  1. **文档模型与存储**：两层状态（删除 `CHANGED` 状态与 `retracted`）、合并引擎去掉 `retracted` 与问题文档分支、第 3 条 SQLite 迁移、`decisions/` 不再加载。
  2. **核心与 CLI**：新 proto 契约；`update --baseline`、`confirm`、`ask`、`review`、`wait`；删除暂存、发送、转向、读取、闭环、绑定、跳过与 Git 钩子相关的命令与 RPC；`check` 去掉 `Pair-Skip` 与问题文档规则；`init` 轻迁移。
  3. **MCP 与通知**：`internal/mcp` 与 `pair mcp`、桌面通知。
  4. **Web 工作台**：窄屏伴随布局、等待列表、决策卡片、文档过目、就地编辑、按需字词差异。
  5. **宿主接入与周边**：插件改为 `.mcp.json` + `.pair/` 写保护 Hook、重写 `SKILL.md`、`scripts/accept-claude.sh`、`testdata/script/*.txtar`、README 与 AGENTS.md。验收时用真实的 `claude -p --plugin-dir plugin/claude-code` 会话跑通 MCP 阻塞调用。

每个阶段的完成标准：`go build ./...`、`go vet ./...` 与全部测试通过，并在临时 Git 仓库中用真实二进制跑通该阶段功能。

## 3. 包结构

```text
cmd/pair/            入口，只调用 internal/cli
proto/pair/v1/       ConnectRPC 契约（唯一的接口事实源）
gen/pair/v1/         buf 生成的 Go 代码（只重新生成，不手改）
internal/doc/        Markdown 解析：Frontmatter、扁平区块、预设组件、引用、归一化与哈希、写回
internal/merge/      文档级三路合并（Frontmatter 按键 + 正文按区块），供 update、工作台编辑与 merge-driver 共用
internal/gitx/       对系统 git 命令的薄封装
internal/repo/       定位工作树与 $GIT_DIR、读取 config.toml、加载 .pair/ 全部文档、scope 匹配
internal/store/      $GIT_DIR/pair/ 运行态：SQLite（阻塞请求、事件）与 bases/、confirmed/ 快照
internal/check/      语法与引用校验、check --diff，可脱离常驻进程运行
internal/core/       业务操作，直接实现生成的 PairServiceHandler 接口；阻塞请求的等待者
internal/daemon/     常驻进程：文件锁、UDS + 127.0.0.1 监听、访问令牌与 Host/Origin 校验、SSE、文件监听、桌面通知
internal/client/     CLI 与 MCP 侧：发现或拉起常驻进程、Connect 客户端、SSE 订阅
internal/output/     面向模型的文本渲染（下一步与修复操作），CLI 与 MCP 共用
internal/mcp/        stdio MCP Server：工具定义与参数映射
internal/cli/        cobra 命令
internal/hook/       宿主 Hook 输入输出适配（Claude Code JSON）
web/                 React + Vite 工作台；web/embed.go 通过 embed 打包 web/dist
plugin/claude-code/  Claude Code 插件：.mcp.json、hooks/hooks.json 与 SKILL.md
scripts/             需要真实宿主的手动验收脚本
testdata/script/     testscript 端到端用例
```

依赖方向：`cli → {client, output, mcp}`；`mcp → {client, output}`；`client → gen`；`daemon → core → {doc, merge, repo, store, check, gitx}`；`check → {doc, repo, gitx}`；`merge → doc`。`cli` 与 `mcp` 都不依赖 `core`，只有 `init`、`check`、`merge-driver` 这类必须脱离常驻进程运行的命令直接调用 `check / merge / repo`。`core → hook`、`cli → hook`：`internal/hook` 只做宿主 JSON 的解析与渲染，不含业务判断；`cli` 只用它取事件名与输入中的工作目录。

## 4. 补充约定

设计文档未写明、实现时按最直接的读法补齐的规则。

### 4.1 进程与通信

- **哪些命令不经常驻进程**：`init`、`check`、`merge-driver` 在进程内直接执行（CI 与 `git merge` 期间不应拉起后台进程）；其余命令与 `pair mcp` 的全部工具一律经 Unix Socket 调用常驻进程，未运行时自动拉起。
- **常驻进程入口**：隐藏子命令 `pair daemon` 以前台方式运行常驻进程，自动拉起时以脱离终端的子进程执行它（Windows 上给它独立的隐藏控制台而不是无控制台进程，否则它调用的每条 git 都要新建控制台）；`pair serve` 确保常驻进程运行并输出界面地址，`pair serve --stop` 停止当前工作树的常驻进程。
- **Socket 路径**：运行目录取 `$PAIR_RUNTIME_DIR`，未设置时依次取 `$XDG_RUNTIME_DIR` 与系统临时目录；其下的每用户私有目录 `pair-<uid>`（权限 `0700`，属主必须是当前用户，否则报错）中的 `<工作树根路径 SHA-256 前 16 位>.sock`；Windows 上私有目录名为 `pair`，访问控制交给 ACL，不检查属主与权限位。路径连同结尾的 NUL 放不进系统上限（macOS 104 字节、Linux 108 字节）时报错，并给出设置更短 `PAIR_RUNTIME_DIR` 的修复命令。
- **运行信息**：`$GIT_DIR/pair/daemon.json` 记录 pid、socket 路径、HTTP 端口与构建指纹；客户端每次建立连接时按其中记录的 socket 连接（没有记录时按上一条推算），因此运行目录环境变量与常驻进程不同也能连上；文件锁被占用却连不上时报错并给出 `kill <pid>`。CLI 发现构建指纹与自身不一致（升级或重新编译）时请求旧进程退出，等它释放文件锁后再拉起，并发的多个 CLI 最终连上同一个新实例。构建指纹取可执行文件的大小与修改时间。工作树未初始化时不拉起常驻进程。
- **`pair mcp` 不按指纹重启**：它与宿主会话同生命周期，可能比常驻进程旧。它连接时不因指纹不一致请求常驻进程退出（否则旧会话会与新 CLI 来回重启常驻进程），常驻进程未运行时按磁盘上的当前可执行文件拉起；调用因契约不兼容失败时工具返回错误，修复操作是重启宿主会话；`pair mcp` 比常驻进程新时重启会话无效，需先执行 `pair serve --stop`。
- **长时 RPC**：`Wait` 是普通的一元 RPC，常驻进程的 HTTP 服务因此不设读写超时，等待时长由客户端上下文控制。
- **事件推送**：RPC 走 Connect，事件流是独立的标准 SSE 端点 `GET /events`，用 `id:` 字段携带递增序号，支持 `Last-Event-ID` 请求头与 `?since=` 参数补发；浏览器直接用 `EventSource`，`pair watch --jsonl` 经 Unix Socket 读同一端点。事件类型为 `doc_changed`、`branch_changed`、`request_changed`，`ids` 分别携带文档 ID 与请求 ID。
- **状态校准与配置**：每个请求开始时按当时的 HEAD 与磁盘内容校准分支与文档索引，紧随 `git checkout` 或外部编辑的命令不依赖文件监听的去抖；文件监听只负责推送事件。`.pair/config.toml` 随索引一起重新读取，内容无效时沿用上一份有效配置。配置项：`ignore_globs`（`check --diff` 忽略的源码路径）、`ask_wait_timeout_secs`（CLI `ask` / `review` / `wait` 单次阻塞等待的默认秒数，内置默认 `90`）。
- **退出码**：成功 0，业务错误与检查未通过 1，用法错误 2；常驻进程判定的参数或输入不合法（`InvalidArgument`）同样为 2。CLI 等待超时、请求被跳过或取消都不是错误，退出码 0。
- **界面访问令牌**：`pair serve` 每次输出的地址带一次性 `?token=`，首个请求用它换取 `HttpOnly; SameSite=Strict` 的会话 Cookie 后令牌作废；`Host` 只接受 `127.0.0.1:<port>` 与 `localhost:<port>`，带 `Origin` 的请求必须同源。Unix Socket 入口不校验令牌，由文件权限隔离。
- **桌面通知**：常驻进程在新建阻塞请求时调用系统通知，标题为请求类型（「待拍板」或「待过目」），正文为请求标题；平台不支持或调用失败时静默忽略，只写日志；环境变量 `PAIR_NO_NOTIFY` 非空时不发通知，供测试使用。

### 4.2 文档模型

- **文档 ID**：`modules/` 与 `flows/` 中的文档 ID 全局唯一，必须与文件名一致。`.pair/` 下其他目录与文件（含旧版的 `decisions/`）不加载、不校验。
- **前言区**：首个 `##` 之前的内容（如 `# 标题` 与导语）作为不受管的前言区参与合并，但不进入 `sections` 表，也不计算确认状态。
- **骨架文档**：模块文档可以只有 Frontmatter 与前言区、没有任何 `##` 区块，`check` 不报错，供轻迁移先建骨架。
- **区块哈希**：从 `##` 标题行起至区块末尾，按设计文档的归一化规则（统一换行、去行尾空白、去首尾空行、保留缩进）计算 SHA-256 前 12 位；标题文字属于区块内容，改标题也算改动。
- **两层状态**：区块的 `confirmed_hash` 等于当前哈希为「已确认」（`confirmed`），否则为「待核对」（`pending`）：包括没有 `confirmed_hash` 的新区块，以及确认后又被改动的区块（保留原 `confirmed_hash`，供按需对比确认原文）。`assumptions` 中的每一条都是待核对细节。
- **对模型的呈现**：`show` 与 MCP `show` 原样输出原文（可直接作为 `update` 的输入底稿），其后按区块顺序逐个标注状态，待核对区块与假设附一句固定提示「待核对：不是硬规则，与实测或新意图冲突时可推翻或发起 ask」。
- **scope 反查**：`lookup` 的参数是目录时按其中已跟踪与未跟踪的文件（不含被 `.gitignore` 与 `ignore_globs` 忽略的）反查，结果取并集；展开不出文件且未被 `.gitignore` 忽略的目录（如刚新建的空目录）与其余路径（含尚不存在的）一样直接按 Glob 匹配；其中文件全被 `ignore_globs` 忽略的目录报告为已忽略。
- **确认原文**：每次写入 `confirmed_hash` 时把区块归一化原文存入 `$GIT_DIR/pair/confirmed/<hash>`；查不到时沿 `git log -- <path>` 回溯并缓存，仍找不到则显示「确认原文未入库」。
- **整文件基准**：`--base` 是文件原始字节的 SHA-256 前 12 位，每次对外输出时全文存入 `$GIT_DIR/pair/bases/<hash>`；缓存未命中时沿该文件的 Git 历史逐版本计算哈希回退查找。

### 4.3 更新与合并

- **`update <id>`**：输入是完整文档（含 Frontmatter）。**`update <id#sec>`**：输入是该区块，首行为 `## 标题 <!-- #sec -->` 时整体替换区块，否则保留原标题只替换正文（沿用原区块标题后与末尾的空行）；输入可以以只含 `assumptions:` 的 Frontmatter 开头，用来整体设置该区块的假设列表，省略则假设不变，此时正文为空表示保留原正文。输入为空或只有空白时按缺少输入拒绝；区块输入使其余区块的切分发生变化（未闭合的代码块或 HTML 注释吞掉其后的区块、夹带其他 `##` 标题）时拒绝写入。
- **`--base` 必填**：更新已存在的文档必须传 `--base`，漏传直接拒绝并输出设计文档 7.1 节格式的修复指令；只有新建文档免传。
- **合并方式**：以基准快照为 base、磁盘当前文件为 ours、按输入构造的新文档为 theirs 做三路合并。正文按区块 ID 合并（前言区视为一个区块），Frontmatter 按键合并，`assumptions` 按条目 ID 合并；某侧是否改动按归一化后的内容判断，但保留行尾两个以上空格的 Markdown 硬换行（只差换行符、空行或行尾零星空白不算改动），两侧都改且只差空白不算冲突；同一区块或同一键两侧都改且结果不同即冲突，冲突时拒绝写入并输出统一格式差异。正文区块顺序与按 id 合并的序列顺序三路合并：只有一侧调整顺序时采用该侧，两侧以不同方式调整时记为冲突（`order`）；YAML 映射的键序不计入语义比较，只调整键序不算改动。未改动区块的字节与其来源版本一致，只在合并后新出现的相邻处按该区块的换行符补空行；Frontmatter 无改动时原样保留字节，有改动时只重新编码值有变化的顶层键，其余顶层键（含其前的注释）沿用 ours 或 theirs 的原文字节，单独编码的部分展开 YAML 别名；`sections` 中任一区块的元数据变化时整个 `sections` 键重新编码。
- **无法按区块合并的已有文档**：含未解决的合并冲突（与 git 一致，行首 `<<<<<<<` 至 `>>>>>>>`；围栏代码块内的开始标记是示例，不算，冲突开始后的结束标记不受围栏影响）或 Frontmatter 不是合法 YAML 的文档视为无法解析，区块 ID 重复的文档无法按区块对齐。两者都只接受整文档输入，且 `--base` 必须等于磁盘当前文件的整文件哈希，此时不做合并、直接覆盖；`confirmed_hash` 取自当前文件仍可读的 Frontmatter（Frontmatter 内的冲突取 ours 一侧），不可读时清空；可读时拒绝缺少 Frontmatter 的输入，原样提交的 Frontmatter 字节不变。`show` 与 `check` 对无法解析的文档给出这条修复命令，区块 ID 重复的文档在按区块更新被拒绝时给出；无法解析的模块按可读的 Frontmatter 继续参与 scope 反查，冲突解决之前 `lookup` 仍能定位它。
- **合并驱动**：同一区块或同一键两侧都改时写入冲突标记并以非零退出，stderr 给出 `pair show` 与整文档覆盖的修复命令。Frontmatter 冲突时标记两侧都是合并结果，只在冲突的键上分别取 ours 与 theirs，键序相同；键序或按 id 合并的序列顺序冲突（`(order)`）时两侧分别采用 ours 与 theirs 的顺序。只有区块顺序冲突时不写标记，按 ours 的顺序写入，stderr 列出两侧的顺序与整文档覆盖命令。任一版本无法解析（如已提交的冲突标记）或合并基带任意长度的冲突标记时退回 `git merge-file` 按行合并并以非零退出，不留下只有 ours 的文件；stderr 指明原因，按行合并的结果仍无法解析或有冲突（冲突落在围栏代码块内时注明）时给出整文档覆盖命令，没有冲突标记但仍无法解析时说明原因并给出整文档覆盖命令，能解析且没有冲突时只要求核对后 `git add`。
- **交叉合并**：`init` 另注册 `merge.pair-virtual`（`pair merge-driver --virtual --marker-size %L`）并设为 `merge.pair.recursive`。git 合并多个合并基得到虚拟 base 时，它能干净合并就照常按区块合并，只有区块顺序冲突时也按区块合并并以 base 的顺序为骨架（按行合并移动过的区块可能把它复制一份，外层合并随之删掉它）；有冲突、任一版本无法解析或带任意长度的冲突标记时按行合并且以零退出，标记长度取 git 给的 `%L`（比外层长），与 git 文本合并得到的虚拟 base 一致。冲突处的标记不等于任何一侧，外层合并见到带标记的 base 就退回按行合并并报冲突，不会把与虚拟 base 相同的一侧当作未改动而静默采用另一侧；`diff3` 风格下外层冲突中嵌着的内层标记更长，与外层标记区分开，Frontmatter 仍按 ours 一侧可读。已初始化的仓库重新执行 `pair init` 生效。
- **已知限制**：未执行 `pair init` 的克隆没有注册合并驱动，git 退回按行合并；冲突落在围栏代码块内时与示例无法区分，检测不到。交叉合并中合并基之间只有区块顺序冲突、且一侧把顺序解决回原样时，外层合并采用另一侧的顺序（不丢内容）。
- **内容输入**：`update` 与 `ask` 从 `--file` 或 stdin 读取，MCP 工具从参数读取；面向模型的提示先给 heredoc（`<<'EOF'`）写法，宿主拒绝写临时文件时仍可直接提交；整文档与决策卡片的提示另注明 `--file` 备选，区块输入较短，只给 heredoc。
- **受控字段**：`update` 一律忽略输入中的 `confirmed_hash`，结果中的值取自磁盘当前文件；Agent 只能经 `--baseline` 写入它。
- **`--baseline`**：本次 `update` 新增的区块（新建文档时即全部区块，向骨架或已有文档追加时即新出现的区块 ID）写入 `confirmed_hash`，用于把首次从已有代码抽出的文档以基线确认态入库；本次改动的既有区块照常为待核对。
- **新建文档**：文件不存在时免传 `--base`，只接受整文档输入，`--kind module|flow` 决定目录（默认 `module`）。
- **成功输出**：写入采用临时文件加重命名；成功后输出新的整文件 base，供连续更新使用。

### 4.4 确认与人工编辑

写入 `confirmed_hash` 的途径，都是写回文件的同步操作，不进入任何队列：

- **确认**（`pair confirm <id[#sec]>` 与工作台「确认」，取代原 `stage confirm`）：区块 `confirmed_hash` 设为当前哈希并清空其 `assumptions`；省略 `#sec` 时确认文档的全部区块。成功后输出新 base。
- **工作台就地编辑**（RPC `Edit`，界面上的「保存并确认」）：输入格式与 `update` 相同，带读取时的 `base`，走同一套三路合并；编辑的目标区块（`id#sec`，即使正文未变）以及正文或 `assumptions` 有变化的区块写入新的 `confirmed_hash` 并缓存确认原文，假设按输入设置。同区块冲突时拒绝，工作台提示并重新载入，不覆盖他人写入。
- **`update --baseline`**：见 4.3。
- **外部编辑器直接改 `.pair/*.md`**：文件监听无法区分是人还是 Agent，改动区块一律为待核对，可在工作台确认或执行 `pair confirm`。文件监听回调中从不写 `.pair/*.md`。

### 4.5 阻塞交互

`ask` 与 `review` 是会话级阻塞请求，存于运行态 SQLite，不写入工作区。多个会话同时等待时各自按请求 ID 独立等待，互不影响。

- **请求 ID 与会话**：请求 ID 为 `r-<n>`（SQLite 自增序号）。每个请求记录发起会话：`pair mcp` 取宿主注入的 `CLAUDE_CODE_SESSION_ID`，没有时取 `mcp-<pid>`，宿主名取 MCP `initialize` 中的 `clientInfo.name`；CLI 取 `--session`，未传时取 `PAIR_SESSION_ID`，宿主名记为 `cli`。会话只是请求上的标签，不单独建表，也不需要注册或绑定；等待列表按会话 ID 分组。
- **状态**：`pending` → `answered`（开发者选了方案、写了自定义回复，或过目点了「通过 / 继续」）| `skipped`（仅 `ask`：按默认 / 暂不决定）| `cancelled`（取消）。终态请求留在库中，界面只列出 `pending`；每次状态变化推送 `request_changed`。
- **取消**：MCP 侧的等待被宿主取消（如 Esc）或 `pair mcp` 与常驻进程的连接断开时，对应 `pending` 请求标为 `cancelled`；CLI 因 `--timeout` 返回时请求保持 `pending`，供 `pair wait` 续等。开发者可在工作台通过 `Respond` 取消任意 `pending` 请求（含 `review`），避免异常残留。
- **创建与等待**：`Ask` / `Review` RPC 校验并创建请求后立即返回请求 ID，阻塞发生在 `Wait`。MCP 的 `ask` / `review` 工具在内部先创建再等待，直到开发者回应才返回。
- **CLI 等待**：`pair ask` / `pair review` 同样先创建再等待，单次等待默认 `ask_wait_timeout_secs`，可用 `--timeout` 覆盖。超时以退出码 0 返回「仍在等待」与续等命令 `pair wait <request-id>`，请求保持 `pending`；开发者在此期间的回应由下一次 `wait` 立即取回。
- **`ask` 校验**：标题非空；正文按文档引擎解析，必须含 `pw:compare` 容器，可含 Mermaid、`pw-layout`、`pw:scenarios`；正文中的 `@module#sec` 引用必须可解析；`targets`（不带 `@` 的 `module#sec`）与 `default_option` 都可省略，兼容还没有模块文档的早期阶段，非空时 `targets` 必须可解析、`default_option` 必须是 `pw:compare` 中的方案 ID。CLI 输入是带 Frontmatter 的 Markdown（`title`、`targets`、`default_option`），MCP 输入是同名参数加 `body`。
- **`ask` 回应**：开发者三选一——点选方案（可附一句备注）、写自定义回复、点「按默认 / 暂不决定」。返回给 Agent 的结果包含状态、方案 ID 与标题、备注、自定义回复、`default_option` 与 `targets`；下一步：已回应时按结论继续执行，跳过时按 `default_option` 继续执行；没有 `default_option` 时跳过代表「暂不决定」，Agent 不就此取舍做选择继续执行；被取消时如实告知未得到回应。
- **`review` 范围**：`targets` 至少一个，可写文档 ID 或 `id#sec`，文档 ID 表示整篇。创建时记录各文档的整文件 base 与各目标区块原文作为过目起点。
- **`review` 回应**：过目视图聚焦展示目标中的改动区块（待核对区块）并高亮假设。开发者对每个区块可以确认（走确认）、就地编辑（走 `Edit`）或附意见，另可写一条总体意见，最后点「通过 / 继续」；「通过 / 继续」本身不改动文档。服务端为每个目标区块给出判定：`noted`（附了意见，若同时被编辑也带回差异）、`edited`（过目期间被编辑，带回相对过目起点的统一格式差异）、`confirmed`（过目期间被确认）、`untouched`（其余）。返回结果包含每个区块的判定、意见、差异、总体意见与各文档的最新 base；下一步：有意见时按意见修改并以新 base 调用 `update`。
- **请求不随分支隔离**：请求记录发起时的分支名供界面展示；切换分支不影响等待。

### 4.6 CLI 与 MCP 工具清单

CLI（面向 Agent 的命令输出遵循设计文档 7.1 节：成功附下一步，失败附修复操作；`--json` 输出响应 JSON）：

```text
pair init                                           # 创建 .pair/、config.toml、.gitattributes，注册合并驱动，输出轻迁移指引
pair serve [--open] [--stop]                        # 确保常驻进程运行并输出界面地址 / 停止
pair status                                         # 文档概况、待核对计数与等待中的请求
pair list [modules|flows]
pair show <id[#sec]>                                # 原文 + 区块状态标注 + 整文件 base
pair lookup <path...>
pair check [--strict] [--diff [<base-ref>]]
pair update <id[#sec]> [--file <f>] [--base <h>] [--kind module|flow] [--baseline]
pair ask [--file <f>] [--session <id>] [--timeout <s>]
pair review <id[#sec]>... [--title <t>] [--message <m>] [--session <id>] [--timeout <s>]
pair wait <request-id> [--timeout <s>]
pair confirm <id[#sec]>
pair mcp                                            # stdio MCP Server，供宿主启动
pair watch --jsonl                                  # 事件流
pair hook before-tool                               # 宿主 PreToolUse Hook
pair merge-driver [--virtual --marker-size <n>] <base> <ours> <theirs>
```

MCP 工具（服务名 `pair`，宿主按自身规则加前缀；每个工具的文本内容与等价 CLI 子命令的输出一致，另附 `structuredContent` 为响应 JSON）：

- `status`、`list {kind?}`、`show {target}`、`lookup {paths}`：读。
- `update {target, content, base?, kind?, baseline?}`：写。
- `ask {title, body, targets, default_option}`：阻塞拍板，见 4.5。
- `review {targets, title?, message?}`：阻塞过目，见 4.5。

### 4.7 RPC 契约

`proto/pair/v1/pair.proto` 中的 `PairService` 收敛为以下 RPC（生成代码同步重建，删除的 RPC 与消息直接移除）：

- 工作区与文档：`Ping`、`Status`、`ListDocs`、`GetDoc`、`Show`、`Lookup`、`Check`、`SectionDiff`（确认原文与当前原文，供界面按需切换字词差异）。`ShowRequest` 删除 `session_id`。
- 写入：`Update`（Agent）、`Edit`（工作台）、`Confirm`。
- 阻塞交互：`Ask`、`Review`、`Wait`、`Respond`（工作台回应）、`ListRequests`。
- 宿主与进程：`Hook`（只剩 `before-tool`）、`Shutdown`。

删除的 RPC：`WaitDecision`、`Drain`、`StageDecide`、`StageNote`、`StageRemove`、`ListFeedback`、`AckRetracted`、`Trigger`、`Bind`、`SkipUpdate`、`SetSessionState`、`ListSessions`。删除的消息与枚举：`Feedback`、`FeedbackKind`、`FeedbackState`、`Decision`、`TargetProgress`、`Session`、`BoundDoc`，以及上述 RPC 的请求与响应消息。

主要消息的变化：

- `DocKind` 只有 `MODULE`、`FLOW`；`SectionStatus` 只有 `CONFIRMED`、`PENDING`；`Section` 删除 `retracted`；`DocSummary` 的计数改为 `section_count`、`pending_count`、`assumption_count`、`workaround_count`；`Doc` 删除 `decision`。
- `UpdateRequest {target, content, base, kind, baseline}`，`UpdateResponse` 删除 `resolved`、`deleted_decisions`、`removed_assumptions`、`retracted`、`open_decisions`。
- `EditRequest {target, content, base}` → `EditResponse {doc_id, base}`；`ConfirmRequest {target}` → `ConfirmResponse {doc_id, sections, base}`。
- `StatusResponse {root, branch, docs, pending_count, assumption_count, waiting, error_count, warning_count, ui_url}`，`waiting` 为等待中的请求数。
- `SessionRef {id, client, cwd}`。
- `Interaction {id, kind, state, session, branch, title, created_at, closed_at, ask, review, answer}`：`kind` 为 `ASK | REVIEW`，`state` 为 `PENDING | ANSWERED | SKIPPED | CANCELLED`。
- `AskCard {body, blocks, targets, options, default_option}`，`options` 为 `pw:compare` 的方案（复用 `BlockItem`）；`ReviewSpec {message, targets, sections}`，`sections` 为过目起点的区块快照（`target`、原文、状态、假设）。
- `Answer {pick, pick_title, note, reply, comment, sections, bases}`：`sections` 为 `ReviewOutcome {target, outcome, note, diff}`，`outcome` 为 `confirmed | edited | noted | untouched`；`bases` 为 `DocBase {doc_id, base}` 列表。
- `AskRequest {session, title, body, targets, default_option}` → `AskResponse {request}`；`ReviewRequest {session, title, message, targets}` → `ReviewResponse {request}`；`WaitRequest {id, timeout_secs, cancel_on_disconnect}`（`timeout_secs` 为 0 表示不限；`cancel_on_disconnect` 为真时调用方断开即取消请求，供 `pair mcp` 使用）→ `WaitResponse {request}`；`RespondRequest {id, pick, note, reply, skip, cancel, comment, section_notes}` → `RespondResponse {request}`，`cancel` 为开发者取消；`ListRequestsRequest {include_closed}` → `ListRequestsResponse {requests}`。
- `HookRequest.event` 只接受 `before-tool`，删除 `env_file`；`HookResponse` 删除 `env_file_append`。
- `Event {seq, type, at, branch, ids}`，删除 `steer` 与 `session_id`，`type` 见 4.1。

### 4.8 运行态存储与迁移

- `$GIT_DIR/pair/` 下：`pair.db`（SQLite，WAL）、`bases/`、`confirmed/`、`daemon.json`、`daemon.log`。
- 已有两条迁移不改，追加第 3 条：

  ```sql
  DROP TABLE feedback;
  DROP TABLE bindings;
  DROP TABLE turns;
  DROP TABLE skips;
  DROP TABLE sessions;
  -- 旧事件类型已不存在; AUTOINCREMENT 保证序号继续递增, Last-Event-ID 补发不会回退.
  DELETE FROM events;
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

- 旧表直接删除而不是删列：`sessions.code` 带 `UNIQUE` 约束，SQLite 的 `DROP COLUMN` 不允许。旧数据（暂存、队列、绑定、跳过原因）全部丢弃。
- 等待者只在常驻进程内存中，不落库。

### 4.9 Web 工作台

- **形态**：窄屏伴随视图，设计宽度 400–520px，与终端或 IDE 并排常驻；不设最小宽度。单栏布局，没有右侧整栏。
- **顶栏**：文档切换器（⌘K，按模块与流程分组，有待核对内容的文档带提示点）与等待列表入口，入口显示等待中的请求数。连接断开时顶栏下方展开一行提示，附可一键复制的 `pair serve --open`。
- **等待列表**：一等入口，按会话分组列出等待回应的请求，每行显示宿主名、会话、请求类型、标题与已等待时长；点选进入请求视图。
- **决策卡片视图（`ask`）**：标题、富渲染的上下文正文（Mermaid、`pw-layout`、`pw:scenarios`、`@module#sec` 引用）、方案卡片（窄屏纵向堆叠），默认方案带标记；底部为备注输入、「选择」、「自定义回复」与「按默认 / 暂不决定」。
- **文档过目视图（`review`）**：Agent 的说明置顶，聚焦展示改动区块，假设高亮；每个区块可确认、就地编辑、附意见；底部为总体意见与「通过 / 继续」。
- **文档视图**：区块始终以富视觉组件渲染（Mermaid 画布、`pw-layout` 线框、`pw:compare` 对比卡、`pw:scenarios` 标签栏、`pw:workaround` 状态卡）；待核对区块与假设轻高亮；顶部吸附的分段控件「全部 / 待核对 / 过渡项」切换筛选，文档没有过渡项时不显示该项；字词差异只在区块待核对且有确认原文时可切换查看。
- **就地编辑**：区块进入编辑态后显示 Markdown 源码编辑器与假设列表编辑，「保存并确认」调用 `Edit`（带进入编辑时读取的 base，确认规则见 4.4），冲突时在编辑器内提示，保留本次编辑并提供复制与载入最新内容。
- **路由**：`#/waiting`（等待列表）、`#/doc/<kind>/<id>[/<sec>]` 与 `#/request/<id>`；首次打开时恰有一个等待中的请求则直达该请求，否则进入等待列表。
- **删除**：右侧整栏（暂存区、待闭环、会话绑定）、`min-w-[60rem]`、问题文档分组、撤回假设的「知晓」、四种状态角标、区块改动后默认退回纯文本字词差异的行为。

### 4.10 校验

- **`check`**：Frontmatter 字段、ID 与文件名一致、每个 `##` 都带锚点、文件级命名空间唯一、容器成对闭合、容器内子项唯一、`@module#sec` 引用可解析；`sections` 中指向不存在区块的元数据报警告。
- **`--strict`**：警告视为错误。
- **`--diff`**：由 CI / PR 检查或开发者显式执行。不带参数检查暂存区（`--cached`），带 `<base-ref>` 检查 `<base-ref>...HEAD`；改动源码命中模块 `scope`（排除 `ignore_globs`）而对应模块文档未改动时报错，列出漏更新模块与修复命令。

### 4.11 宿主接入

本轮只接入 Claude Code。插件内容：

- **`.mcp.json`**：注册 stdio 服务 `pair`，命令为 `pair mcp`。
- **`hooks/hooks.json`**：只保留 `PreToolUse` → `pair hook before-tool`，只做一件事：拒绝 `Edit / Write / MultiEdit / NotebookEdit` 写入 `.pair/**`，原因中给出 MCP `update` 工具与等价的 `pair update` 命令；其余情况不输出，交给宿主默认的权限流程。
- **`skills/pair/SKILL.md`**：规定读写文档、记录假设、何时 `ask`、何时 `review`，以及两层状态的约束力（已确认规则必须遵守，待核对细节不当死规矩）。
- **删除**：`SessionStart` / `CwdChanged`、`UserPromptSubmit`、`PostToolUse`、`Stop`、`SessionEnd` 五类 Hook，以及 `session-start`、`prompt-submit`、`after-tool`、`before-stop`、`session-end` 子命令、会话短码与 `PAIR_SESSION_ID` 注入、`pair session state`。
- **失败处理**：拦截只通过 JSON 输出表达，`pair hook` 永远不以退出码 2 结束。不在已初始化的工作树中时静默放行；其他失败以退出码 1 结束并把原因写到 stderr，宿主显示为非阻塞错误。
- **实测结论**（Claude Code 2.1.334，`claude -p` 挂载记录全部消息的探针 stdio 服务）：
  - **进度令牌**：`tools/call` 的 `_meta` 总带 `progressToken`，`-p` 模式也带。
  - **自动转后台**：默认不转；设置 `CLAUDE_AUTO_BACKGROUND_TASKS=1` 后超过 120 秒的调用转为后台任务，调用本身继续运行，结果以任务通知送达；`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0` 关闭转后台。
  - **空闲超时**：超过 `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT` 无响应也无进度时宿主放弃调用并返回错误，不向服务发送 `notifications/cancelled`；每 10 秒一次进度通知时 60 秒的调用正常完成，进度通知会重置空闲计时。
  - **中断**：中断 `claude -p` 时工具结果为「用户不想继续」，服务没有收到 `notifications/cancelled`，宿主随即结束服务进程。
- **据此的等待与取消实现**：
  - **心跳**：`pair mcp` 的 `ask` / `review` 等待期间，请求带进度令牌时每 15 秒发送一次进度通知，避免空闲超时。
  - **取消**：`pair mcp` 以 `WaitRequest.cancel_on_disconnect` 等待。工具调用的上下文被取消（宿主发送 `notifications/cancelled`）或 `pair mcp` 进程退出时，`Wait` 连接断开，常驻进程把仍为 `pending` 的请求标为 `cancelled`。宿主既不发取消也不结束进程时请求保持 `pending`，由开发者在工作台取消。
  - **常驻进程退出**：常驻进程自身关闭导致的断开不算取消；`pair mcp` 重新连接（必要时拉起常驻进程）后继续等待同一请求。
  - **转后台**：不做处理，调用在后台继续等待，回应仍送回原会话。

## 5. 验收标准

各阶段审查按此逐条核对。

- `update` 与工作台编辑后未改动区块与 Frontmatter 的字节完全一致，Git Diff 只出现真正修改的行。
- 代码块与 HTML 注释中的 `##` 不会被识别为区块边界。
- `update` 忽略输入中的 `confirmed_hash`；已确认区块被 `update` 改动后保留原 `confirmed_hash`，状态为待核对，界面可按需查看相对确认原文的字词差异。
- `update --baseline` 新增的区块为已确认。
- 已存在文档漏传 `--base` 时拒绝写入，并输出设计文档 7.1 节格式的修复指令。
- 工作台编辑落盘后改动区块为已确认；base 过期且同区块冲突时拒绝，不覆盖他人写入。
- 两个会话同时 `ask`，开发者回应其中一个，只有对应会话返回，另一个继续等待。
- MCP `ask` / `review` 阻塞到开发者回应才返回；CLI 在等待超时后以退出码 0 返回续等命令，`pair wait` 能取回期间的回应。
- `review` 返回每个区块的判定、意见、人工编辑差异与最新 base。
- 新阻塞请求触发桌面通知；通知不可用时不影响请求。
- 文件监听回调中从不写 `.pair/*.md`。
- 合并驱动对 Frontmatter 邻行改动与不同区块改动自动合并，同区块冲突时写入冲突标记并以非零退出。
- `check --diff` 在源码命中 `scope` 而模块文档未改时报错并给出修复命令。
- `before-tool` 拒绝编辑工具写入 `.pair/**`，其余调用不输出。
- 同一工作树只有一个常驻进程；断线重连凭 `Last-Event-ID` 补发错过的事件。
- 非本机 `Host`、跨站 `Origin`、无令牌或无 Cookie 的界面请求被拒绝。
- 工作台在 400px 宽度下可完成等待列表、拍板、过目与编辑。
- 所有面向模型的成功输出附带下一步提示，失败输出附带可直接执行的修复命令。

## 6. 并行开发约定

- 并行修改只按互不重叠的包目录拆分，不使用 Git Worktree。
- 只有主会话执行 `go get`、`go mod tidy`、`buf generate` 与提交；子任务不改 `go.mod`、`proto/` 与 `gen/`，缺依赖或契约字段时在结果中提出。
- 审查只读，修复串行进行。
