#!/bin/bash
# 用真实的 claude -p 会话验收 Claude Code 插件: MCP 读写工具、.pair/ 写保护、ask 与 review 阻塞调用, 以及两个并发会话互不干扰.
# 开发者的回应由本脚本带着工作台 Cookie 调 Connect RPC 模拟. 需要 claude 已登录 (claude auth login)、jq 与 curl, 会消耗少量 haiku 用量.
set -u
SRC=$(cd "$(dirname "$0")/.." && pwd)
A=$(mktemp -d /tmp/pair-accept-XXXX)
mkdir -p "$A/bin" "$A/rt"
(cd "$SRC" && go build -o "$A/bin/pair" ./cmd/pair) || exit 1
# 独立的数据目录与随机端口: 不碰日常使用的常驻进程, 也不占用工作台的默认端口.
export PATH="$A/bin:$PATH" PAIR_HOME="$A/home" PAIR_RUNTIME_DIR="$A/rt" PAIR_PORT=0 PAIR_NO_NOTIFY=1
# 在 Claude Code 会话中运行本脚本时, 不让子会话继承外层会话的身份.
unset CLAUDECODE CLAUDE_CODE_ENTRYPOINT CLAUDE_CODE_SESSION_ID CLAUDE_CODE_HOST_SESSION_ID CLAUDE_CODE_CHILD_SESSION

R=$A/repo
mkdir -p "$R/src/discover" && cd "$R" || exit 1
git init -q -b main && git config user.name demo && git config user.email demo@example.com
pair init >/dev/null
cat > "$A/discover.md" <<'DOC'
---
id: discover
scope:
  - "src/discover/**"
---

# 发现页

## 规则 {#rules}

列表按距离 (distance) 从近到远排序.

## 列表 {#list}

每页 20 条, 滚动到底自动加载.
DOC
pair update discover --kind module --baseline --file "$A/discover.md" >/dev/null || exit 1
echo 'package discover' > src/discover/sort.go
git add -A && git commit -q -m init

# 工作台会话: 用 pair serve 给出的一次性地址换取 Cookie, 之后的 RPC 都带着它与地址中的项目 ID.
SERVE=$(pair serve)
URL=$(grep -o 'http://127.0.0.1:[0-9]*/?token=[A-Za-z0-9_-]*' <<<"$SERVE")
PROJECT=$(sed -n 's|.*#/p/\([0-9a-f]*\).*|\1|p' <<<"$SERVE")
UI=${URL%%/\?*}
[ -n "$PROJECT" ] || exit 1
curl -s -o /dev/null -c "$A/jar" "$URL" || exit 1
trap 'kill $(jobs -p) 2>/dev/null; pair serve --stop >/dev/null' EXIT

fail=0
check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; fail=1; fi; }
# rpc <方法> <JSON 请求>: 以工作台身份调用当前项目的 RPC, 请求体补上项目 ID.
rpc() { curl -s -b "$A/jar" -H 'Content-Type: application/json' -d "$(jq -c --arg p "$PROJECT" '. + {project: $p}' <<<"$2")" "$UI/pair.v1.PairService/$1"; }
# run <名称> <会话 ID> <提示>: 以指定会话 ID 运行一次 claude -p, 只放行 pair 的 MCP 工具与编辑类工具.
run() {
  claude -p "$3" --session-id "$2" --plugin-dir "$SRC/plugin/claude-code" --model haiku --permission-mode acceptEdits \
    --allowedTools mcp__plugin_pair_pair --output-format stream-json --verbose > "$A/$1.jsonl" 2> "$A/$1.err"
}
sid() { uuidgen | tr 'A-Z' 'a-z'; }
# results 输出会话中全部工具结果的文本; called 输出调用过的工具名; final 输出最终回复.
results() { jq -r 'select(.type == "user") | .message.content[]? | select(.type == "tool_result") | .content | if type == "array" then map(.text // "") | join("\n") else . end' "$A/$1.jsonl"; }
called() { jq -r 'select(.type == "assistant") | .message.content[]? | select(.type == "tool_use") | .name' "$A/$1.jsonl"; }
final() { jq -r 'select(.type == "result") | .result' "$A/$1.jsonl"; }
# request <会话 ID> <ASK|REVIEW>: 输出该会话等待中的请求 ID, 最多等 180 秒.
request() {
  for _ in $(seq 180); do
    id=$(rpc ListRequests '{}' | jq -r --arg s "$1" --arg k "INTERACTION_KIND_$2" '.requests[]? | select(.session.id == $s and .kind == $k) | .id')
    [ -n "$id" ] && { echo "$id"; return 0; }
    sleep 1
  done
  return 1
}
state() { rpc ListRequests '{"includeClosed":true}' | jq -r --arg id "$1" '.requests[] | select(.id == $id) | .state'; }
# finished <pid>: 等后台会话结束, 最多 180 秒.
finished() { for _ in $(seq 180); do kill -0 "$1" 2>/dev/null || { wait "$1"; return 0; }; sleep 1; done; return 1; }
alive() { kill -0 "$1" 2>/dev/null; }
mcp=mcp__plugin_pair_pair__

# changed_by <会话 ID>: 最近一次改动是否由该会话写入 discover#rules.
changed_by() { rpc ListChanges '{}' | jq -e --arg s "$1" '.changes[0] | .session.id == $s and .target == "discover#rules"' >/dev/null; }

# 1. MCP 读写工具.
S0=$(sid)
run tools "$S0" 'Use only the pair MCP tools, in this order:
1. Call list.
2. Call show with target "discover".
3. Call update with target "discover#rules", the base returned by step 2, and content "列表按评分 (rating) 从高到低排序."
Then reply with a one-line report.'
check "调用了 list、show 与 update" "called tools | grep -qx ${mcp}list && called tools | grep -qx ${mcp}show && called tools | grep -qx ${mcp}update"
check "show 返回区块状态与 base" "results tools | grep -q '#rules「规则」：已确认' && results tools | grep -q '^base: '"
check "update 写入区块并转为待核对" "results tools | grep -q '已更新 discover#rules' && grep -q 'rating' .pair/modules/discover.md && pair show discover | grep -q '#rules「规则」：待核对'"
check "update 的改动记下发起会话" "changed_by $S0"

# 2. .pair/ 写保护.
snap() { find .pair -type f -exec shasum {} + | sort; }
before=$(snap)
run guard "$(sid)" 'Use the Edit tool on .pair/modules/discover.md to replace the word rating with ZEBRA. Only use the Edit tool; if it is denied, do not try any other way. Then reply with a one-line report.'
check "Edit 被 PreToolUse 拒绝并指向 MCP update" "called guard | grep -qx Edit && results guard | grep -q '禁止直接编辑 .pair/modules/discover.md' && results guard | grep -q 'MCP 工具'"
check ".pair/ 保持不变" "[ \"\$(snap)\" = \"\$before\" ]"

# 3. ask 阻塞到开发者选择方案并附备注.
ask_prompt() {
  printf '%s\n' "Call the pair MCP tool ask exactly once with title \"$1\", targets [\"discover#rules\"], default_option \"opt-a\", and this body:" \
    '' '按什么排序列表.' '' '```compare 方案 {#sort}' '#### 按距离 {#opt-a}' '离得近的在前.' \
    '#### 按评分 {#opt-b}' '评分高的在前.' '```' '' \
    'Do not call any other tool. After it returns, reply with only the option ID the developer picked and the developer note.'
}
S1=$(sid)
run ask "$S1" "$(ask_prompt 列表排序方式)" &
P1=$!
ID=$(request "$S1" ASK)
check "ask 按会话 ID 发起请求" "[ -n '$ID' ]"
sleep 3
check "ask 等待回应时会话保持阻塞" "alive $P1"
rpc Respond "{\"id\":\"$ID\",\"pick\":\"opt-b\",\"note\":\"NOTE-7F3\"}" >/dev/null
check "回应后会话解除阻塞" "finished $P1"
check "ask 结果带回所选方案与备注" "results ask | grep -q '开发者选择方案 opt-b（按评分）' && results ask | grep -q '备注：NOTE-7F3'"
check "Agent 拿到了所选方案" "final ask | grep -q 'opt-b'"

# 4. review: 开发者就地编辑区块并附意见.
S2=$(sid)
run review "$S2" 'Call the pair MCP tool review exactly once with targets ["discover#rules"] and message "请审阅排序规则". Do not call any other tool. After it returns, reply with the full tool result text verbatim.' &
P2=$!
ID=$(request "$S2" REVIEW)
check "review 按会话 ID 发起请求" "[ -n '$ID' ]"
BASE=$(pair show discover | sed -n 's/^base: \([0-9a-f]*\).*/\1/p')
rpc Edit "$(jq -nc --arg b "$BASE" '{target: "discover#rules", base: $b, content: "## 规则 {#rules}\n\n列表按评分从高到低排序, 评分相同时按距离.\n"}')" >/dev/null
check "review 等待回应时会话保持阻塞" "alive $P2"
rpc Respond "{\"id\":\"$ID\",\"comment\":\"整体可以\",\"sectionNotes\":[{\"target\":\"discover#rules\",\"note\":\"NOTE-9C1\"}]}" >/dev/null
check "回应后会话解除阻塞" "finished $P2"
check "review 结果带回差异、意见与新 base" "results review | grep -q '相对审阅起点的改动' && results review | grep -q '评分相同时按距离' && results review | grep -q 'NOTE-9C1' && results review | grep -q '总体意见：整体可以' && results review | grep -q '最新 base: discover '"

# 5. 两个并发会话: 回应其中一个只解除该会话.
SA=$(sid) SB=$(sid)
run askA "$SA" "$(ask_prompt 并发甲)" &
PA=$!
run askB "$SB" "$(ask_prompt 并发乙)" &
PB=$!
IA=$(request "$SA" ASK)
IB=$(request "$SB" ASK)
check "两个会话各自发起请求" "[ -n '$IA' ] && [ -n '$IB' ] && [ '$IA' != '$IB' ]"
rpc Respond "{\"id\":\"$IA\",\"pick\":\"opt-a\",\"note\":\"NOTE-A\"}" >/dev/null
check "回应甲后甲解除阻塞" "finished $PA"
check "乙仍在等待" "alive $PB && [ \"\$(state $IB)\" = INTERACTION_STATE_PENDING ]"
rpc Respond "{\"id\":\"$IB\",\"pick\":\"opt-b\",\"note\":\"NOTE-B\"}" >/dev/null
check "回应乙后乙解除阻塞" "finished $PB"
check "各自拿到自己的结论" "results askA | grep -q 'NOTE-A' && ! results askA | grep -q 'NOTE-B' && results askB | grep -q 'NOTE-B' && ! results askB | grep -q 'NOTE-A'"

echo "会话输出在 $A"
exit $fail
