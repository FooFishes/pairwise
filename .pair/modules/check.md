---
id: check
scope:
  - "internal/check/**"
sections:
  meta:
    confirmed_hash: "52d9a08a4386"
---

# 文档校验

校验文档语法与引用，并通过 `check --diff` 检查改动源码对应的模块文档是否同步更新。不依赖常驻进程，可直接用于 CI。

## 区块元数据 <!-- #meta -->

- Frontmatter `sections` 中没有对应区块的条目报警告 `stale-meta`，修复操作是恢复同名锚点的区块或重新提交文档。
- `confirmed_hash` 与 `pending` 由常驻进程维护，`check` 不校验其取值。
