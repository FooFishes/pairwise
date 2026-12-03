---
id: workbench
scope:
  - "web/embed.go"
  - "web/index.html"
  - "web/src/App.tsx"
  - "web/src/main.tsx"
  - "web/src/index.css"
  - "web/src/lib/**"
  - "web/src/components/app-bar.tsx"
  - "web/src/components/kit.tsx"
  - "web/src/components/ui/**"
sections:
  layout:
    confirmed_hash: "ae82859cf1ce"
  routes:
    confirmed_hash: "5248c4fbf899"
  app-bar:
    confirmed_hash: "63d4242d31ba"
    pending: ["ad8a69ccc8bf"]
  sync:
    confirmed_hash: "1a36fe31fba6"
  notify:
    confirmed_hash: "544c6cfcc6ca"
  embed:
    confirmed_hash: "0b0ff127f742"
---

# 工作台

与终端并排使用的本地工作台框架：顶栏、导航与主题，经 Connect 调用常驻进程，并通过 SSE 事件流实时刷新。前端产物内嵌进 `pair` 二进制。

## 形态与布局 <!-- #layout -->

工作台是窄屏伴随视图，与终端或 IDE 并排常驻，不设最小宽度。整页单栏：固定顶栏加一个可滚动的主区，内容最大宽度 `44rem` 并水平居中。

```pw-layout
工作台
  顶栏（半透明材质，吸顶）
    文档切换器
    「待回应」入口
    连接断开提示（仅断线时展开）
  主区（独立滚动）
    当前视图：文档 / 请求 / 等待列表
```

- 切换视图时主区回到顶部，并以短暂的淡入上移过渡；同一文档内切换区块不重建视图，由文档视图自行滚动定位。
- 请求视图的底部操作栏吸附在主区底部，因此请求视图不留底部空白，其余视图保留底部留白。
- 明暗外观跟随系统；系统开启「减少动态效果」时动画随之减弱。

## 路由与首次打开 <!-- #routes -->

当前视图保存在 `location.hash` 中，可直接分享或刷新：

| 路由 | 视图 |
|---|---|
| `#/doc/<kind>/<id>[/<sec>]` | 文档视图，`kind` 为 `module` 或 `flow`，带 `sec` 时定位到该区块 |
| `#/request/<id>` | 单个请求 |
| `#/waiting` | 等待列表 |

地址未指定视图时，待文档与请求列表都加载完成后按下图选择初始视图，并以替换方式写入地址，不产生历史记录：

```mermaid
flowchart TD
  S["打开工作台"] --> H{"地址指定了视图？"}
  H -->|"是"| V["按地址打开"]
  H -->|"否"| P{"等待中的请求数"}
  P -->|"恰好 1 条"| R["直接打开该请求"]
  P -->|"多于 1 条"| W["等待列表"]
  P -->|"0 条"| D{"有文档？"}
  D -->|"是"| F["第一篇模块文档<br/>没有模块时取第一篇流程"]
  D -->|"否"| W
```

- 每次主动跳转都会递增序号，重复点击同一目标（如同一个 `@module#sec` 引用）也会再次滚动定位。

## 顶栏 <!-- #app-bar -->

- **文档切换器**：左侧显示当前文档标题，点击或按 `⌘K`（`Ctrl+K`）打开 Spotlight 式搜索面板。文档按「模块」「流程」分组，可按标题、ID 与路径搜索；含待核对区块或待核对条目的文档带橙色提示点；面板底部显示仓库名与当前分支。
- **「待回应」入口**：右侧按钮进入等待列表；有等待中的请求时变为强调色并显示数量徽标。
- **连接断开提示**：SSE 连接断开时，顶栏下方展开「连接已断开，正在重连…」，并附一键复制的 `pair serve --open`；重连成功后自动收起。

## 数据同步 <!-- #sync -->

工作台与常驻进程同源，经 Connect 调用 RPC，认证依赖会话 Cookie。查询结果不按时间过期，窗口重新聚焦也不刷新，数据变化完全由 SSE 事件驱动失效。

```mermaid
sequenceDiagram
  participant W as 工作台
  participant D as 常驻进程
  W->>D: GET /events（EventSource）
  D-->>W: doc_changed / request_changed / branch_changed
  W->>W: 使对应查询失效并重新获取
  Note over W,D: 断线后浏览器携带 Last-Event-ID 自动重连
  D-->>W: 补发错过的事件
  W->>W: 重连成功后整体刷新全部查询
```

| 事件 | 失效范围 |
|---|---|
| `doc_changed` | 文档列表、状态概况，以及 `ids` 命中的文档与区块差异；`ids` 为空时视为全部命中 |
| `request_changed` | 请求列表与状态概况 |
| `branch_changed` | 全部查询 |

- 确认、就地编辑与回应请求等写操作成功后立即使相关查询失效，不等待 SSE 事件。
- 写操作失败默认以浮层提示错误文案；就地编辑的错误由编辑器自行展示。

## 新请求提示 <!-- #notify -->

- 出现新的等待中请求时弹出浮层提示「新的决策请求」或「新的审阅请求」，正文为请求标题，附「查看」按钮直达该请求；正在查看的请求不提示。
- 首次加载时已存在的请求不提示。
- 页面标题在有等待中的请求时显示为「(n) Pairwise」，否则为「Pairwise」。

## 构建与内嵌 <!-- #embed -->

- `pnpm -C web build` 将产物写入 `web/dist/`，`web/embed.go` 通过 `embed` 将其打包进 `pair` 二进制，常驻进程在本地端口上直接提供静态资源。
- 前端尚未构建时 `web/dist/` 中只有 `.gitkeep`，二进制照常编译。
