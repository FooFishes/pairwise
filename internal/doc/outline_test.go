package doc

import (
	"slices"
	"strings"
	"testing"
)

// dump 把条目树写成「标记 首行(下级…)」的形式.
func dump(ps []*Point) string {
	var out []string
	for _, p := range ps {
		first, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
		s := p.Marker + first
		if len(p.Children) > 0 {
			s += "(" + dump(p.Children) + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// find 返回自身文字首行包含 text 的条目.
func find(ps []*Point, text string) *Point {
	for _, p := range ps {
		if first, _, _ := strings.Cut(p.Text, "\n"); strings.Contains(first, text) {
			return p
		}
		if c := find(p.Children, text); c != nil {
			return c
		}
	}
	return nil
}

func section(t *testing.T, body string) (*Document, *Section) {
	t.Helper()
	d := mustParse(t, "## 标题 <!-- #s -->\n"+body)
	return d, d.Section("s")
}

func TestPoints(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"段落与列表", "导语\n\n- 甲\n- 乙\n  - 乙一\n  - 乙二\n\n    补充\n", "导语 •甲 •乙(•乙一 •乙二(补充))"},
		{"有序列表与续行", "1. 一\n续行\n2. 二\n", "1.一 2.二"},
		{"加粗段落引出其后内容", "**要点**\n\n- 甲\n\n说明\n\n**另一个**\n\n正文\n", "**要点**(•甲 说明) **另一个**(正文)"},
		{"冒号段落引出列表、表格与代码块", "两种方式：\n\n- 甲\n\n上限:\n\n| 项 | 值 |\n|---|---|\n| a | 1 |\n\n无关：\n\n段落\n", "两种方式：(•甲) 上限:(| 项 | 值 |) 无关： 段落"},
		{"小标题按级别嵌套", "### 一\n正文\n#### 细分\n- 甲\n### 二\n", "### 一(正文 #### 细分(•甲)) ### 二"},
		{"容器与注释", "<!-- 备注 -->\n前文\n\n<!-- pw:compare id=\"c\" -->\n#### 甲 <!-- #a -->\n内容\n<!-- /pw:compare -->\n\n```mermaid\ngraph\n```\n", "前文 <!-- pw:compare id=\"c\" --> ```mermaid"},
	}
	for _, tt := range tests {
		_, s := section(t, tt.in)
		if got := dump(s.Points); got != tt.want {
			t.Errorf("%s: points = %s, want %s", tt.name, got, tt.want)
		}
	}
	d, s := section(t, "- 甲 `60 秒` 与 `10 次`\n  - 乙 `x`\n")
	a := s.Points[0]
	if len(a.Codes) != 2 || string(d.Text(a.Codes[1])) != "10 次" || a.Text != "甲 `60 秒` 与 `10 次`\n" || a.Children[0].Text != "乙 `x`\n" {
		t.Errorf("codes = %+v text = %q", a.Codes, a.Text)
	}
	// 序号与缩进不计入条目哈希.
	_, s2 := section(t, "1. 前\n2. 甲 `60 秒` 与 `10 次`\n   - 乙 `x`\n")
	if got := s2.Points[1]; got.Hash != a.Hash || got.Marker != "2." {
		t.Errorf("hash %s != %s", got.Hash, a.Hash)
	}
}

func TestCovered(t *testing.T) {
	tests := []struct{ name, base, with string }{
		{"段落之间的段落", "甲\n\n乙\n", "甲\n\nNEW\n\n乙\n"},
		{"区块开头的段落", "\n甲\n", "\nNEW\n\n甲\n"},
		{"区块末尾的段落", "甲\n", "甲\n\nNEW\n"},
		{"紧凑列表的末项", "- 甲\n\n后文\n", "- 甲\n- NEW\n\n后文\n"},
		{"紧凑列表的首项", "前文\n\n- 甲\n", "前文\n\n- NEW\n- 甲\n"},
		{"松散列表的中间项", "- 甲\n\n- 乙\n", "- 甲\n\n- NEW\n\n- 乙\n"},
		{"松散列表的末项", "- 甲\n\n后文\n", "- 甲\n\n- NEW\n\n后文\n"},
		{"叶子列表项的第一个下级", "- 甲\n- 乙\n", "- 甲\n  - NEW\n    - 更深\n- 乙\n"},
		{"加粗段落及其下级整体", "甲\n\n**乙**\n", "甲\n\n**NEW**\n\n- 一\n- 二\n\n**乙**\n"},
		{"下一个区块之前", "甲\n\n## 后 <!-- #t -->\n", "甲\n\nNEW\n\n## 后 <!-- #t -->\n"},
	}
	for _, tt := range tests {
		_, base := section(t, tt.base)
		d, s := section(t, tt.with)
		p := find(s.Points, "NEW")
		if p == nil {
			t.Fatalf("%s: 未找到条目", tt.name)
		}
		if got := d.HashWith(s, []string{p.Hash}); got != base.Full {
			t.Errorf("%s: covered = %q", tt.name, d.Covered(s, []string{p.Hash}))
		}
		if s.Hash != s.Full || d.HashWith(s, []string{"000000000000"}) != s.Full {
			t.Errorf("%s: 无匹配条目时区块哈希应等于全文哈希", tt.name)
		}
	}
	// Frontmatter 中的 pending 在解析时生效; 位于待核对条目内部的不重复去除.
	_, base := section(t, "- 甲\n")
	_, with := section(t, "- 甲\n- NEW\n  - 下级\n")
	p := find(with.Points, "NEW")
	d := mustParse(t, "---\nsections:\n  s:\n    confirmed_hash: \""+base.Full+"\"\n    pending: [\""+p.Children[0].Hash+"\", \""+p.Hash+"\"]\n---\n## 标题 <!-- #s -->\n- 甲\n- NEW\n  - 下级\n")
	if s := d.Section("s"); d.Status(s) != StatusConfirmed || s.Full == s.Hash || len(d.Pending(s)) != 1 {
		t.Errorf("status = %v pending = %d", d.Status(s), len(d.Pending(s)))
	}
}

func TestMarkPending(t *testing.T) {
	const old = "要点\n\n- 甲\n  - 甲一\n- 乙\n- 待\n  - 待一\n"
	tests := []struct {
		name, cur string
		want      []string
	}{
		{"未改动", old, []string{"待"}},
		{"新增同级条目", old + "- 新\n", []string{"待", "新"}},
		{"在已有条目下新增细则", "要点\n\n- 甲\n  - 甲一\n  - 甲二\n- 乙\n  - 乙一\n- 待\n  - 待一\n", []string{"甲二", "乙一", "待"}},
		{"改动条目自身文字时整条待核对", "要点\n\n- 甲改\n  - 甲一\n- 乙\n- 待\n  - 待一\n", []string{"甲改", "待"}},
		{"改动待核对条目的下级时整条继续待核对", "要点\n\n- 甲\n  - 甲一\n- 乙\n- 待\n  - 待一\n  - 待二\n", []string{"待"}},
		{"待核对条目内部的内容移到外面仍待核对", "要点\n\n- 甲\n  - 甲一\n- 乙\n- 待一\n", []string{"待一"}},
		{"删除不产生待核对条目", "要点\n\n- 甲\n- 待\n  - 待一\n", []string{"待"}},
		{"已有条目换位置不算新增", "- 乙\n- 甲\n  - 甲一\n\n要点\n", nil},
	}
	_, o := section(t, old)
	pending := []string{find(o.Points, "待").Hash}
	for _, tt := range tests {
		_, c := section(t, tt.cur)
		var want []string
		for _, w := range tt.want {
			want = append(want, find(c.Points, w).Hash)
		}
		if got := MarkPending(c, o, pending); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v (%s)", tt.name, got, want, dump(c.Points))
		}
	}
	// 要点自身未变时, 其下的待核对细则继续待核对.
	nested := []string{find(o.Points, "甲一").Hash}
	for _, cur := range []string{old, old + "- 新\n"} {
		_, c := section(t, cur)
		want := []string{find(c.Points, "甲一").Hash}
		if cur != old {
			want = append(want, find(c.Points, "新").Hash)
		}
		if got := MarkPending(c, o, nested); !slices.Equal(got, want) {
			t.Errorf("下级待核对: got %v, want %v (%s)", got, want, dump(c.Points))
		}
	}
}

func TestSetCodeAndRemove(t *testing.T) {
	d, s := section(t, "- 间隔 `60 秒`，上限 `10 次`\n  - 细则\n\n后文\n")
	p := s.Points[0]
	raw, err := d.SetCode(p, 1, "10 次", "5 次")
	if err != nil || !strings.Contains(string(raw), "上限 `5 次`\n  - 细则") {
		t.Errorf("SetCode = %q, %v", raw, err)
	}
	for _, bad := range []struct {
		i        int
		old, new string
	}{{2, "", "x"}, {0, "旧值", "x"}, {0, "60 秒", " "}, {0, "60 秒", "a`b"}, {0, "60 秒", "a\nb"}} {
		if _, err := d.SetCode(p, bad.i, bad.old, bad.new); err == nil {
			t.Errorf("SetCode(%d, %q, %q) 应失败", bad.i, bad.old, bad.new)
		}
	}
	if got := string(d.Remove(s, p.Children[0])); got != "## 标题 <!-- #s -->\n- 间隔 `60 秒`，上限 `10 次`\n\n后文\n" {
		t.Errorf("Remove = %q", got)
	}
	if got := string(d.Remove(s, p)); got != "## 标题 <!-- #s -->\n\n后文\n" {
		t.Errorf("Remove = %q", got)
	}
}
