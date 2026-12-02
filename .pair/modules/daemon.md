---
id: daemon
scope:
  - "internal/daemon/**"
---

# 常驻进程

每个工作树一个常驻进程：用文件锁保证单实例，同一套 HTTP 处理同时监听私有 Unix Socket（供 CLI 与 MCP）和 `127.0.0.1` 随机端口（供工作台，校验访问令牌、Host 与 Origin）。另负责 SSE 事件流、文件监听与桌面通知。
