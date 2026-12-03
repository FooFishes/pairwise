---
id: mcp
scope:
  - "internal/mcp/**"
---

# MCP 服务

`pair mcp` 提供的 stdio MCP 服务，作用于启动目录所在的项目，只负责工具定义与参数映射，结果文本与同名 CLI 命令一致。`ask` 与 `review` 在其中阻塞等待，期间定时发送进度通知，宿主断开时取消请求。
