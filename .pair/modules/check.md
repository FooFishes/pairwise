---
id: check
scope:
  - "internal/check/**"
---

# 文档校验

校验文档语法与引用，并通过 `check --diff` 检查改动源码对应的模块文档是否同步更新。不依赖常驻进程，可直接用于 CI。
