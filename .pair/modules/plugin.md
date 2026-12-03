---
id: plugin
scope:
  - "plugin/**"
  - ".claude-plugin/**"
  - "scripts/**"
---

# Claude Code 插件

Claude Code 插件与插件市场清单：注册 MCP 服务 `pair mcp`，以 `PreToolUse` Hook 禁止编辑工具直接写入 `.pair/`，并以 `SKILL.md` 规范 Agent 的文档读写与请求时机。`scripts/` 中是以真实宿主会话验收插件的脚本，在独立的 `PAIR_HOME` 与随机工作台端口下运行，不影响日常使用的常驻进程；模拟工作台的请求带上 `pair serve` 输出地址中的项目 ID。

## 要点与细则的写法 <!-- #outline -->

`SKILL.md` 要求 Agent 把开发者提出的要求写成要点，自行补全的细节写在要点之下：

- 细则不限于列表，段落、表格、代码块与图表均可。
- 阈值、时长、次数等可调的值写成行内代码，供开发者在工作台直接改值。
- 向已确认区块补充的条目自动记为待核对；已确认的文字原样保留，改动它会使整个区块回到待核对。
- 区块输入不带 Frontmatter。
