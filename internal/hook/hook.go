// Package hook 适配 Claude Code 的 Hook 协议: 解析宿主写入 stdin 的 JSON, 把 Pairwise 的回应渲染成宿主读取的 stdout JSON.
// 只做协议转换, 不含业务判断.
package hook

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// BeforeTool 是 pair hook 唯一接受的事件, 插件把宿主的 PreToolUse 挂到它上面.
const BeforeTool = "before-tool"

// Input 是宿主 Hook 输入中 Pairwise 用到的字段.
type Input struct {
	// Cwd 是宿主调用 Hook 时的工作目录.
	Cwd      string `json:"cwd"`
	ToolName string `json:"tool_name"`
	// ToolInput 的结构随工具而定: before-tool 收到全部工具的调用, MCP 工具的同名字段可能不是字符串, 因此按工具取用时再解码.
	ToolInput json.RawMessage `json:"tool_input"`
}

// Parse 解析宿主写入 stdin 的 JSON.
func Parse(payload []byte) (*Input, error) {
	in := &Input{}
	if err := json.Unmarshal(payload, in); err != nil {
		return nil, fmt.Errorf("宿主 Hook 输入不是合法的 JSON: %w", err)
	}
	return in, nil
}

// EditPath 返回 Edit / Write / MultiEdit / NotebookEdit 的目标路径, 其他工具返回空字符串.
func (in *Input) EditPath() string {
	var key string
	switch in.ToolName {
	case "Edit", "Write", "MultiEdit":
		key = "file_path"
	case "NotebookEdit":
		key = "notebook_path"
	default:
		return ""
	}
	var v map[string]any
	if json.Unmarshal(in.ToolInput, &v) != nil {
		return ""
	}
	s, _ := v[key].(string)
	return s
}

// Deny 把拒绝本次工具调用的原因渲染成 PreToolUse 的 stdout JSON, reason 为空时返回 nil 表示不输出.
// 只给出 deny 而不给 allow, 不绕过宿主的权限确认.
func Deny(reason string) ([]byte, error) {
	if reason == "" {
		return nil, nil
	}
	out := map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": reason,
	}}
	// 提示中的 `<hash>` 等占位符按原样输出, 便于阅读.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(out)
	return b.Bytes(), err
}
