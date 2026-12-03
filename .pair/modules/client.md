---
id: client
scope:
  - "internal/client/**"
---

# 常驻进程客户端

CLI 与 MCP 侧访问常驻进程的入口：发现或自动拉起用户级常驻进程，在构建指纹变化时重启它，把当前工作树登记为项目并取得项目 ID，经 Unix Socket 调用 Connect 接口并订阅单个项目的 SSE 事件流。
