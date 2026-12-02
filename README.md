# Pairwise

Pairwise 让开发者与 Coding Agent 围绕仓库内的可视化产品文档实时协作。Agent 通过 MCP 工具或 `pair` 命令读写 `.pair/` 中的模块与流程文档，用 Mermaid、页面线框与方案对比表达设计，把自行补全的细节记为假设；遇到需要拍板的取舍时发起决策卡片，写完一批文档时请开发者过目，并阻塞等待回应。开发者在与终端并排的本地工作台中阅读、就地编辑与确认区块，回应 Agent 的请求。

文档分两层：已确认区块是 Agent 必须遵守的规则，待核对区块与假设是可以推翻的草稿。

## 安装

- Homebrew：`brew install --cask foofishes/tap/pair`
- 从源码构建（需要 Go 与 pnpm，界面产物会打进二进制）：

  ```bash
  pnpm -C web install && pnpm -C web build && go build -o bin/pair ./cmd/pair
  ```

## 快速开始

```bash
cd your-repo
pair init          # 创建 .pair/、注册 Git 合并驱动，输出轻迁移指引
pair serve --open  # 打开本地工作台
```

已有代码的仓库不必一次迁完。`pair init` 输出的轻迁移指引交给 Agent 执行：

1. 先为每个页面或子系统建立只含 `id`、`scope` 与导语的模块骨架。
2. 首次处理某个模块时再拆分区块、补齐图表。从已有代码抽出的区块以 `--baseline` 写入，直接作为已确认规则。
3. 需要开发者拍板之处发起决策卡片。

## 接入 Claude Code

安装插件：

```text
/plugin marketplace add FooFishes/pairwise
/plugin install pair@pairwise
```

插件包含三部分：

- 注册 MCP 服务 `pair mcp`，提供 `status`、`list`、`show`、`lookup`、`update`、`ask`、`review` 工具。
- `PreToolUse` Hook，拒绝编辑工具直接写入 `.pair/`。
- `SKILL.md`，规定读写文档、可视化写法与 `ask` / `review` 的时机。

MCP 服务与 Hook 都直接执行 `pair`，启动 Claude Code 的环境中 `PATH` 必须能找到它。

其他支持 MCP 的宿主注册 stdio 服务 `pair mcp` 即可。不支持 MCP 时，Agent 可以调用同名 CLI 命令。

## 命令

- `pair init`：初始化 `.pair/` 并注册合并驱动。
- `pair serve [--open] [--stop]`：启动或停止当前工作树的常驻进程，输出工作台地址。
- `pair status`、`pair list`、`pair show <id[#sec]>`、`pair lookup <path...>`：查看文档与状态。
- `pair update <id[#sec]> [--base <hash>] [--kind module|flow] [--baseline]`：三路合并写入文档。
- `pair confirm <id[#sec]>`：确认区块。
- `pair ask`、`pair review <id[#sec]...>`、`pair wait <request-id>`：发起决策或过目请求，等待开发者回应。
- `pair check [--strict] [--diff [<base-ref>]]`：校验语法与引用。`--diff` 检查改动的源码是否同步更新了模块文档，适合放进 CI。
- `pair mcp`：stdio MCP 服务，供宿主启动。
- `pair watch --jsonl`：输出文档、分支与请求变更的事件流。

运行 `pair <命令> --help` 查看完整参数。

## 文档

- [产品与架构设计](docs/pair_product_design.md)
- [技术选型](docs/tech_stack.md)
- [开发计划与补充约定](docs/plan.md)
- 参与开发见 [AGENTS.md](AGENTS.md)
