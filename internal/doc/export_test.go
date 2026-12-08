package doc

import "testing"

func TestExport(t *testing.T) {
	resolve := func(t Target) (string, bool) {
		switch t.String() {
		case "flow#start":
			return "「开始」（流程）", true
		case "flow":
			return "「流程」", true
		}
		return "", false
	}
	tests := []struct{ name, in, want string }{
		{"Frontmatter、锚点与总览草图", "---\nid: x\nsections:\n  a:\n    confirmed_hash: \"1\"\n---\n\n# 文档\n\n```sketch 总览\n```\n\n导语\n\n## 甲 {#a}\n\n正文\n",
			"# 文档\n\n导语\n\n## 甲\n\n正文\n"},
		{"编号、值与草图引用", "## 甲 {#a}\n\n说明，等待 {90} 秒，`{1}` 不变。\n\n```sketch 图\n```\n\n- (1) 规则 {3} 次。\n  - (2) 下级。\n\n| 情况 | 结果 |\n|---|---|\n| (3) 甲 | {5} |\n",
			"## 甲\n\n说明，等待 90 秒，`{1}` 不变。\n\n- 规则 3 次。\n  - 下级。\n\n| 情况 | 结果 |\n|---|---|\n| 甲 | 5 |\n"},
		{"小节与引用", "## 甲 {#a}\n\n见 @flow#start 与 @flow，@none#x 不变。\n\n### 一 {#s1}\n\n- 规则。\n",
			"## 甲\n\n见 「开始」（流程） 与 「流程」，@none#x 不变。\n\n### 一\n\n- 规则。\n"},
		{"方案对比展开为小标题", "## 甲 {#a}\n\n````compare 两种方案 {#c}\n#### 方案 A {#oa}\n剔除 {3} 项。\n```mermaid\ngraph\n```\n#### 方案 B {#ob}\n保留\n````\n\n尾注\n",
			"## 甲\n\n### 两种方案\n\n#### 方案 A\n\n剔除 3 项。\n```mermaid\ngraph\n```\n\n#### 方案 B\n\n保留\n\n尾注\n"},
		{"小节中的场景", "## 甲 {#a}\n\n### 一 {#s}\n\n```scenarios {#sc}\n#### 场景 {#x}\n内容\n```\n",
			"## 甲\n\n### 一\n\n#### 场景\n\n内容\n"},
		{"过渡做法写成引用块", "## 甲 {#a}\n\n```workaround 排序 {until=\"接口上线\"}\n前端本地排序 {10} 条。\n\n第二段\n```\n",
			"## 甲\n\n> **过渡做法（解除条件：接口上线）**\n>\n> 前端本地排序 10 条。\n>\n> 第二段\n"},
	}
	for _, tt := range tests {
		d := mustParse(t, tt.in)
		if got := string(d.Export(resolve)); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}
