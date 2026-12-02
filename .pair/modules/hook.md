---
id: hook
scope:
  - "internal/hook/**"
---

# 宿主 Hook 适配

适配 Claude Code 的 Hook 协议：解析宿主写入 stdin 的 JSON，并把 Pairwise 的回应渲染成宿主读取的 stdout JSON。只做协议转换，不含业务判断。
