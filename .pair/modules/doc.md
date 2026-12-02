---
id: doc
scope:
  - "internal/doc/**"
---

# 文档模型

解析 `.pair/` 中的模块与流程文档：Frontmatter、扁平的 `##` 区块、预设组件（`pw:compare`、`pw:scenarios`、`pw:workaround`）、`@module` 与 `@module#sec` 引用，以及区块归一化与哈希。读写一律基于原文字节区间切分与拼接，不经过语法树往返，未改动的区块与 Frontmatter 字节保持不变。
