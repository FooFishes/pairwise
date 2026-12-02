---
id: repo
scope:
  - "internal/repo/**"
---

# 工作树与配置

定位工作树与 `$GIT_DIR`，读取 `.pair/config.toml`，加载 `.pair/` 中的全部文档，并按模块 `scope` 把源码路径反查到模块。
