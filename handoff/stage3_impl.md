# DX 重构阶段 3：Web 工作台交接

阶段 3 按 [docs/plan.md](../docs/plan.md) 第 2 节第 4 步与 4.9 节重写 Web 工作台。改动只在 `web/`，`plugin/claude-code/` 与周边文档未动，留给阶段 4。

视觉按 Apple 的系统风格设计：

- 分组背景上放圆角卡片，用 inset grouped 列表。
- 半透明材质的顶栏与底栏。
- 分段控件与大标题。
- 系统语义色（系统蓝强调，橙色表示待核对，绿色表示已确认），浅色与深色都适配。

## 对齐基准

所有边距都在浏览器里实测过。测的是文字字面、图标笔画和色块的可见边缘，不是元素盒子。

- **列边缘**：大标题、元信息、分段控件、标签胶囊、底栏输入框与按钮、顶栏切换器文字与等待胶囊，都贴同一条内容列边缘。
  - 实测偏差为 0。
  - 无底色的文字按钮用负外边距抵消自身内边距，让文字贴边。
- **卡片**：区块卡片与正文卡片四边都是 16px。
  - 标题行高等于控件行高 24px，图标按钮上下等量溢出，不撑高卡片。
  - 最右侧是图标时，按笔画对齐 16px；是「确认」胶囊时，按胶囊外缘对齐。
- **嵌套卡片**：方案、对比项、过渡做法、假设、差异、代码块，四边都是 14px。
  - 正文用 `text-box: trim-both text` 裁掉首末行的半行距，让文字边缘与内边距精确相等。
- **分组列表**：行左右都是 16px，组头文字与行内容同在 16px 内缩线上。
  - chevron 与箭头图标按笔画补偿内缩，例如 chevron 的盒子右侧有 6px 空白，所以用 `pr-2.5`。
- **图标与文字的列对齐**：图标与下方文字同列时，按 lucide 图标笔画的实测内缩补负外边距，例如灯泡 3.5px、沙漏 3px。
- **胶囊**：带图标的胶囊左侧按笔画计算内边距，使左右留白相等，偏差不超过 0.5px。
  - 等待胶囊的计数角标与胶囊同心：上下右都是 6px。
- **垂直中心**：标题、胶囊、图标按钮、分段标签的中心偏差不超过 0.3px。

## 界面结构

- **外壳**（`App.tsx`）：
  - 顶栏下是单栏滚动区，内容最大宽度 44rem，宽屏居中，不设最小宽度。
  - 路由切换时内容淡入上移，并回到顶部。
  - 首次打开时：恰有一个等待中的请求就直达该请求，否则进入等待列表。
  - 有新请求时弹出带「查看」的提示。
  - 标签页标题前缀为等待数，如 `(2) Pairwise`。
- **顶栏**（`app-bar.tsx`）：
  - 左侧是文档切换器。按钮显示当前文档，⌘K 打开 Spotlight 式面板（radix Dialog 加 cmdk），按模块、流程分组，有待核对内容的文档带橙点。面板底部显示仓库名与分支。
  - 右侧是等待入口，有请求时变为着色胶囊，带数字角标。
  - 连接断开时，顶栏下方展开一行：红色脉动点、「连接已断开, 正在重连」，以及可一键复制的 `pair serve --open`。
- **路由**：
  - `#/doc/<kind>/<id>[/<sec>]`
  - `#/request/<id>`
  - `#/waiting`
- **等待列表**（`waiting-view.tsx`）：
  - 数据来自 `ListRequests` 与 SSE `request_changed`。
  - 按会话分组，组头为宿主与会话 ID。
  - 每行依次是：类型图标（拍板为蓝色路标，过目为绿色眼睛）、标题、类型、实时已等待时长、指示箭头。
  - 悬停时出现「取消请求」，两步确认后发送 `Respond{cancel}`。
  - 「最近结束」默认收起，最多 8 条。
- **请求页头**（`request-view.tsx`）：
  - 类型图标与类型名，已结束时附结论胶囊。
  - 大标题。
  - 结构化元信息：宿主、会话、已等待或结束于、编号。
  - 等待中的请求在右上角可取消。
- **拍板视图**：
  - 卡片中完整渲染上下文区块。
  - `pw:compare` 的方案为可点选的单选卡片，选中后描蓝边并显示勾选圆。窄屏纵向堆叠，宽屏并排。默认方案带「默认」胶囊。
  - 关联区块是分组列表：每行展开后，通过 `GetDoc` 实时预览该区块；行尾按钮在文档中打开该区块。
  - 底栏是材质底栏，包含：
    - 备注或回复输入框，⌘↩ 提交；
    - 「按默认继续」或「暂不决定」：`Respond{skip}`；
    - 「自定义回复」：`Respond{reply}`；
    - 主按钮「选择「X」」：`Respond{pick, note}`。
  - 已结束的请求在页头下方显示结论卡片：方案与备注、回复，或采用的默认方案。
- **过目视图**（`review-view.tsx`）：
  - Agent 的说明以绿色浅底卡片置顶。
  - 区块按实时 `GetDoc` 渲染，复用文档视图的区块卡片，可确认、编辑，标题上方链接到所属文档。
  - 每个区块可「附意见」，输入框一经打开就保持展开。
  - 待核对区块数介于 0 与全部之间时，显示分段控件「待核对 / 全部」，默认只看待核对。
  - 底栏输入总体意见，「通过 / 继续」发送 `Respond{comment, sectionNotes}`。
  - 区块已被删除时，回退显示过目起点的快照。
  - 已结束的请求显示总体意见与逐区块结论，结论是分组列表，可展开人工编辑的差异。
- **文档视图**（`doc-view.tsx`、`section.tsx`）：
  - 大标题：类型、标题、路径、scope 胶囊、引用胶囊、诊断卡片。
  - 吸顶的材质筛选栏：分段控件「全部 / 待核对 n / 过渡项 n」，文档没有过渡项时不显示「过渡项」；右侧为「全部确认」。
  - 每个区块是一张卡片：
    - 待核对区块带浅橙描边与「待核对」胶囊；
    - 假设显示为橙色浅底提示框；
    - 卡片右上角依次是差异切换、编辑、「确认」，后两项只在需要时出现。
  - 字词差异只在区块待核对且有 `confirmedHash` 时可切换。按需请求 `SectionDiff`，用 `diffWords` 与 `Intl.Segmenter` 生成。
- **就地编辑**（`section-editor.tsx`，懒加载）：
  - CodeMirror 6 编辑带锚点的标题行与正文。
    - 编辑器内容不带末尾换行，保存时补回，所以上下留白相等。
    - 自定义克制的语法高亮：标题与强调只加粗，注释与引用用次要文字色，不加下划线。
  - 下方是假设列表编辑，可添加、删除、修改。
  - ⌘S 或 ⌘↩ 保存，调用 `Edit`，`base` 取进入编辑时读取的值。保存成功后提示「已保存, 区块已确认」。
  - 遇到 `Aborted` / `FailedPrecondition` 时，在编辑器内提示「与最新内容冲突」，编辑内容不丢失，并提供：
    - 「复制本次编辑」；
    - 「载入最新内容」：重新拉取文档，重置编辑器与 base。
- **富视觉组件**（`blocks.tsx`）：
  - Mermaid 图表：直接放在卡片上，不加灰底画布，按 Apple 的克制风格重做：
    - 节点：无描边的浅灰填充圆角块，字重 500。判断节点改为浅蓝底的六边形，渲染前把 `id{文字}` 改写为 `id{{文字}}`，免得菱形比同级节点大一圈。
    - 连线：用 dagre 布局与平滑曲线，1.5px 浅灰线，箭头小。连线标签用 12px 次要文字色。
    - 子图：浅底圆角区域。状态图的起止点用实心圆与圆环。时序图的参与者是圆角填充块，生命线为虚线。
    - 外观：classic，关掉渐变描边与投影。
    - 缩放下限为 0.86，标签不小于 12px。更宽的图表左对齐，可平移，未显示的一侧渐隐。
  - `pw-layout` 线框：描边容器加填充色叶子。
  - `pw:compare` 对比卡。
  - `pw:scenarios`：分段控件切换场景。
  - `pw:workaround` 过渡做法卡片：标题、正文、解除条件。
  - 正文中的 `@doc#sec` 引用为胶囊链接，解析不到时置灰。

## 组件删改清单

- **新增**：
  - 组件：
    - `components/app-bar.tsx`：顶栏、切换器、断开提示。
    - `components/kit.tsx`：`Segmented`、`LargeTitle`、`Group`、`KindTile`、`Capsule`。
    - `components/waiting-view.tsx`
    - `components/request-view.tsx`
    - `components/review-view.tsx`
    - `components/request-parts.tsx`：`StateChip`、`Meta`、`CancelButton`、`Footer`。
    - `components/section-editor.tsx`
  - 工具模块：
    - `lib/ui.ts`：`fade`、`isPending`、`scrollToSection`、`submitOnModEnter`、`requestMeta`。
    - `lib/choice.ts`：方案选择上下文。
    - `lib/time.ts`：秒级时钟与时长格式。
    - `lib/theme.ts`：`useDark`。
- **重写**：
  - `App.tsx`、`main.tsx`、`index.css`（Apple 语义色、材质、发丝线、正文排版）。
  - `lib/rpc.ts`、`lib/queries.ts`、`lib/nav.ts`。
  - `components/blocks.tsx`、`section.tsx`、`doc-view.tsx`、`mermaid.tsx`（只改主题与外观）。
  - ui 原语：
    - `button`：填充、着色、灰色、无底色、ghost、破坏性。
    - `textarea`、`tooltip`、`skeleton`、`kbd`、`sonner`。
- **删除**：
  - `components/sidebar.tsx`、`inspector.tsx`、`compose.tsx`。
  - ui 原语：`badge`、`empty`、`field`、`input-group`、`input`、`label`、`popover`、`separator`、`spinner`、`switch`、`tabs`、`toggle`、`toggle-group`。
  - 旧的暂存、发送、转向、绑定、撤回知晓与状态角标逻辑，`min-w-[60rem]`。

## 新增依赖

均精确锁定版本：

- `@uiw/react-codemirror@4.25.14`、`@codemirror/lang-markdown@6.5.3`：就地编辑。编辑器按需懒加载，不进首屏包。
- `@codemirror/language@6.13.1`、`@lezer/highlight@1.2.5`：编辑器的自定义高亮样式。两者原本已是上一条的传递依赖，这里只是显式声明。
- `cmdk@1.1.1`：⌘K 文档切换器。

## 校验结果

- 构建、lint、Go 测试：
  - `pnpm -C web build` 通过，包含 `tsc -b`。
  - `pnpm -C web lint`（oxlint）0 警告 0 错误。
  - `go build -o bin/pair ./cmd/pair` 通过。
  - `go test ./...` 全部通过。
- 真实浏览器：在临时仓库运行 `bin/pair serve`，在 400px 与 1280px 宽度、浅色与深色下逐项验证。下列各项都在 Apple 风格与对齐修正之后重新验过：
  - 首次打开自动路由；新请求提示；等待列表分组与实时时长。
  - 拍板：选方案加备注提交后，`pair ask` 输出「开发者选择方案 dim (置底并标灰)」与备注。
  - 过目：编辑时磁盘上同区块被改，保存会出现冲突提示，编辑内容保留；「载入最新内容」后显示最新文本。
  - 就地编辑保存：Git Diff 只有该行与 Frontmatter 的 `confirmed_hash`，空行与末尾换行都不变。
  - 新请求提示：位于顶栏下方，与内容列对齐。
  - 断开提示：停止常驻进程后出现，含复制命令胶囊。
  - ⌘K：↓ 加回车选中后跳转到对应文档。
  - 场景切换。
  - 关联区块展开预览。
  - 已结束拍板的结论卡片。
  - 材质：`getComputedStyle` 读到 `blur(20px) saturate(1.8)`。
  - 取消：等待中的过目两步取消后变为「已取消」，等待入口计数同步减少。
  - 文档视图：分段筛选「待核对」只剩待核对区块；字词差异正确高亮新增文本；Mermaid、线框、场景、过渡做法渲染正常；吸顶筛选栏的材质模糊生效。
  - ⌘K 切换器的分组、橙点、键盘选择。
  - 宽屏下方案卡片并排，窄屏下堆叠。
  - 控制台无错误。
- 只在重设计前验过：
  - 自定义回复的提交；
  - 过目的附意见、总体意见与结论回传；
  - 首次打开自动路由。

  这几项的逻辑在重设计中没有改动。

## 实现中的坑

- Tailwind v4 的 lightningcss 会把同时写的 `backdrop-filter` 与 `-webkit-backdrop-filter` 合并，结果只留下带前缀的那条，Chrome 上材质失去模糊。`material` 工具类因此改用 `@apply backdrop-blur-[20px] backdrop-saturate-[1.8]`。
- 区块卡片上与 `shadow-card` 同时使用的任意值阴影 `shadow-[inset_3px_0_0_var(--pending),var(--shadow-card)]` 没有生效。原因未深究，待核对高亮改为 `ring-1 ring-pending/35`。
- 行内按钮在块级容器里，负的下外边距不会收缩行高，需要让容器成为 flex 才能生效（如「附意见」）。
- Mermaid 的缩放下限原先是硬性 `min-width`，在 400px 下图表比画布宽 9px，左右不对称。现在超出不到两个内边距时允许继续缩小，完整放下并居中。
- radix Dialog 关闭时默认把焦点还给触发按钮，键盘操作后会留下焦点环。切换器关闭时不回焦。
- Mermaid 12 默认用 neo 外观（自带灰色投影与渐变描边）和 ELK 布局（只出直角折线，`flowchart.curve` 不生效），因此显式设置 `look: "classic"`、`layout: "dagre"`、`useGradient: false`、`dropShadow: "none"`。
- 状态图终点由外圆填充、外圆描边与内圆三条路径组成，样式按这个结构分别覆盖。
- cmdk 的 `Command.Item` 必须在 `<Command>` 内；shadcn 的 `CommandDialog` 不包这一层，打开时会崩溃。现直接用 radix Dialog 加显式的 `<Command>`。

## 留给阶段 4 的对接注意点

- **plan 4.9 措辞与实现的差异**，需同步改文档：
  - 路由多了 `#/waiting`。
  - 筛选实现为分段控件「全部 / 待核对 / 过渡项」，取代「一键筛选只看待核对、保留只看过渡项」的开关式描述。
  - 「连接断开时显示状态点」实现为断开时展开的提示行，含复制 `pair serve --open`。
- **插件**（沿用阶段 2 的清单）：
  - `plugin/claude-code/hooks/hooks.json` 仍注册已删除的 `session-start`、`prompt-submit`、`after-tool`、`before-stop`、`session-end`，在宿主中会报错，只应保留 `PreToolUse` → `pair hook before-tool`。
  - 需新增 `plugin/claude-code/.mcp.json`。
  - `skills/pair/SKILL.md`、`scripts/accept-claude.sh`、README.md、AGENTS.md 仍是旧版。
- **SKILL.md 可直接引用的工作台文案**：
  - 拍板的跳过按钮文案取决于有无默认方案：「按默认继续」或「暂不决定」。
  - 过目的提交按钮为「通过 / 继续」。
  - 开发者可在等待列表取消任意请求，Agent 收到的是 `cancelled`。
- **accept-claude.sh**：MCP 阻塞调用在真实 `claude -p` 会话中的验收需要人在工作台回应，脚本可改用 `Respond` 的 Connect 请求模拟，与端到端用例一致。
