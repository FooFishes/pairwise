---
id: store
scope:
  - "internal/store/**"
sections:
  records:
    confirmed_hash: "871b689d5161"
---

# 运行态存储

每个项目的 `$GIT_DIR/pair/` 下的运行态：SQLite 记录阻塞请求与事件，`bases/` 存整文件基准快照，`confirmed/` 存区块确认原文。

## 读取旧记录 <!-- #records -->

读取库中的请求与事件时忽略记录里已移除的字段，旧版本写入的记录仍可列出。
