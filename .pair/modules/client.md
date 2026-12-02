---
id: client
scope:
  - "internal/client/**"
---

# 常驻进程客户端

CLI 与 MCP 侧访问常驻进程的入口：发现或自动拉起当前工作树的常驻进程，在构建指纹变化时重启它，经 Unix Socket 调用 Connect 接口并订阅 SSE 事件流。
