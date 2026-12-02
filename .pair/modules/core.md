---
id: core
scope:
  - "internal/core/**"
---

# 业务核心

常驻进程托管的全部业务操作，直接实现生成的 `PairServiceHandler`：文档读写与确认、源码反查、决策与审阅等阻塞请求及其等待者，以及每次请求前对分支与磁盘内容的校准。
