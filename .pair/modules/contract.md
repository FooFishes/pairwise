---
id: contract
scope:
  - "proto/**"
  - "gen/**"
  - "web/src/gen/**"
  - "buf.yaml"
  - "buf.gen.yaml"
---

# 接口契约

ConnectRPC 契约是常驻进程对外接口的唯一事实源。`buf generate` 同时生成 Go 与 TypeScript 代码，生成代码只重新生成、不手改。
