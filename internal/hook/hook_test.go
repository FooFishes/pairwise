package hook

import "testing"

// 输入取自 Claude Code Hook 文档中的示例 (https://code.claude.com/docs/en/hooks).
func TestParse(t *testing.T) {
	for _, c := range []struct {
		name, payload string
		path          string
	}{
		{"Bash", `{"session_id":"abc123","transcript_path":"/home/user/.claude/projects/.../transcript.jsonl","cwd":"/home/user/my-project",
			"permission_mode":"default","hook_event_name":"PreToolUse","tool_name":"Bash",
			"tool_input":{"command":"npm test","description":"Run test suite","timeout":120000,"run_in_background":false},"tool_use_id":"toolu_01ABC123"}`, ""},
		{"Write", `{"session_id":"abc123","cwd":"/p","hook_event_name":"PreToolUse","tool_name":"Write",
			"tool_input":{"file_path":"/path/to/file.txt","content":"file content"}}`, "/path/to/file.txt"},
		{"NotebookEdit", `{"session_id":"abc123","cwd":"/p","tool_name":"NotebookEdit","tool_input":{"notebook_path":"/p/a.ipynb","new_source":"x"}}`, "/p/a.ipynb"},
		// before-tool 收到全部工具的调用, MCP 工具的同名字段不是字符串时不能使解析失败.
		{"MCP", `{"session_id":"abc123","cwd":"/p","tool_name":"mcp__docker__exec","tool_input":{"command":["ls","-l"],"file_path":{"a":1}}}`, ""},
	} {
		in, err := Parse([]byte(c.payload))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if in.EditPath() != c.path || in.Cwd == "" {
			t.Errorf("%s: cwd %q, path %q", c.name, in.Cwd, in.EditPath())
		}
	}
	if _, err := Parse([]byte(`not json`)); err == nil {
		t.Error("非法 JSON 未报错")
	}
}

func TestDeny(t *testing.T) {
	got, err := Deny("改用 `pair update <id>`")
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"改用 ` + "`pair update <id>`" + `"}}` + "\n"
	if err != nil || string(got) != want {
		t.Errorf("Deny = %s, %v; want %s", got, err, want)
	}
	if got, err := Deny(""); got != nil || err != nil {
		t.Errorf("空原因 = %s, %v", got, err)
	}
}
