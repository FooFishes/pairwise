---
id: merge
scope:
  - "internal/merge/**"
---

# 三路合并

文档级三路合并，供 `update`、工作台编辑与 Git 合并驱动共用。Frontmatter 按 YAML 键递归合并，正文以前言区与各 `##` 区块为单位按区块 ID 合并；同一键或同一区块两侧改动且结果不同即冲突，未改动的部分原样保留字节。
