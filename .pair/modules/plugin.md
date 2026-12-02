---
id: plugin
scope:
  - "plugin/**"
  - ".claude-plugin/**"
  - "scripts/**"
---

# Claude Code 插件

Claude Code 插件与插件市场清单：注册 MCP 服务 `pair mcp`，以 `PreToolUse` Hook 禁止编辑工具直接写入 `.pair/`，并以 `SKILL.md` 规范 Agent 的文档读写与请求时机。`scripts/` 中是以真实宿主会话验收插件的脚本。
