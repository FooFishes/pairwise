# Pairwise

Pairwise 让开发者与 Coding Agent 围绕仓库内的可视化产品文档实时协作。Agent 通过 MCP 工具或 `pair` 命令读写 `.pair/` 中的模块与流程文档，使用 Mermaid、页面线框与方案对比表达设计，自行补全的细节写成要点下的条目，由常驻进程自动记为待核对；遇到需要决策的设计取舍时提交决策卡片，完成一批文档改动后发起文档审阅，并阻塞等待回应。开发者在与终端并排的本地工作台中阅读、就地编辑并确认区块，实时回应 Agent 的请求。

文档分为两层状态：**已确认区块**是 Agent 必须遵守的强制规则，**待核对区块与待核对条目**是可随时修订的草稿。

## 安装

- **Homebrew**：`brew install --cask foofishes/tap/pair`
- **从源码构建**（需要 Go 与 pnpm，工作台前端产物将内嵌至二进制文件）：

  ```bash
  pnpm -C web install && pnpm -C web build && go build -o bin/pair ./cmd/pair
  ```

## 快速开始

```bash
cd your-repo
pair init          # 初始化 .pair/ 目录、注册 Git 合并驱动并输出轻迁移指引
pair serve --open  # 启动常驻进程并在浏览器中打开本地工作台
```

常驻进程按用户唯一，不与项目绑定：在任意已初始化的仓库中执行 `pair` 命令或调用 MCP 工具时，该仓库会自动登记为项目。工作台地址固定为 `http://127.0.0.1:7247`，可以长期开着，在一处查看全部项目的文档与等待中的请求，也可以在其中添加与移除项目。

已有代码的仓库无需一次性迁完，可将 `pair init` 输出的轻迁移指引交给 Agent 分步执行：

1. 先为开发者能感知的每件事（页面、一组命令、一项能力）创建仅含 `id`、`scope` 与导语的模块骨架。
2. 首次处理某个模块时再拆分区块并补充图表。从已有代码抽取的区块附加 `--baseline` 写入，直接记为已确认规则。
3. 遇到需要开发者决策之处，发起决策卡片。

## 接入 Claude Code

安装插件：

```text
/plugin marketplace add FooFishes/pairwise
/plugin install pair@pairwise
```

插件包含三部分：

- 注册 MCP 服务 `pair mcp`，提供 `status`、`list`、`show`、`lookup`、`update`、`delete`、`ask`、`review` 工具。
- `PreToolUse` Hook，禁止编辑工具直接写入 `.pair/`。
- `SKILL.md`，规范文档读写、可视化写法以及 `ask` 与 `review` 的使用时机。

MCP 服务与 Hook 均直接调用 `pair`，启动 Claude Code 时需确保 `pair` 位于 `PATH` 中。

其他支持 MCP 的宿主可直接注册 stdio MCP 服务 `pair mcp`；不支持 MCP 的宿主可调用同名 CLI 命令。

## 常用命令

- `pair init`：初始化 `.pair/` 目录、注册 Git 合并驱动并输出轻迁移指引。
- `pair serve [--open] [--stop]`：启动、连接或停止常驻进程，并输出工作台地址；可在任意目录执行。
- `pair project add [<dir>]`、`pair project remove [<dir>|<id>]`、`pair project list`：管理登记的项目。
- `pair status`、`pair list`、`pair show <id[#sec]>`、`pair lookup <path...>`：查看文档概况、内容、状态与源码映射。
- `pair update <id[#sec]> [--base <hash>] [--kind module|flow] [--baseline]`：三路合并更新文档或区块。
- `pair confirm <id[#sec]>`：确认区块并清空待核对条目。
- `pair ask`、`pair review <id[#sec]...>`、`pair wait <request-id>`：发起决策或审阅请求，等待开发者回应。
- `pair check [--strict] [--diff [<base-ref>]]`：校验文档语法与引用。`--diff` 检查改动源码对应的模块文档是否同步更新，适用于 CI。
- `pair mcp`：启动 stdio MCP 服务，供宿主调用。
- `pair watch --jsonl`：持续输出当前项目文档、分支与请求变更的事件流。

环境变量 `PAIR_HOME`（默认 `~/.pairwise`）指定常驻进程的数据目录，`PAIR_PORT`（默认 `7247`）指定工作台端口。

执行 `pair <命令> --help` 查看完整参数说明。

## 相关文档

- [产品与架构设计](docs/pair_product_design.md)
- [技术选型](docs/tech_stack.md)
- [开发计划与补充约定](docs/plan.md)
- 参与开发见 [AGENTS.md](AGENTS.md)
