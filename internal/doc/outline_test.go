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
	d := mustParse(t, "## 标题 {#s}\n"+body)
	return d, d.Section("s")
}

func TestPoints(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"段落与列表", "导语\n\n- 甲\n- 乙\n  - 乙一\n  - 乙二\n\n    补充\n", "导语 •甲 •乙(•乙一 •乙二(补充))"},
		{"有序列表与续行", "1. 一\n续行\n2. 二\n", "1.一 2.二"},
		{"小节标题容纳小节内容", "导语\n\n### 一 {#a}\n正文\n\n- 规则\n### 二\n", "导语 ### 一 {#a}(正文 •规则) ### 二"},
		{"带类型的块与代码块各是一个条目", "<!-- 备注 -->\n前文\n\n```compare 方案 {#c}\n#### 甲 {#a}\n内容\n```\n\n```mermaid\ngraph\n```\n", "前文 ```compare 方案 {#c} ```mermaid"},
		{"表格的每一行是下级条目", "| 情况 | 结果 |\n|---|---|\n| (2) 甲 | 显示 |\n| 乙 | 不显示 |\n", "| 情况 | 结果 |(| (2) 甲 | 显示 | | 乙 | 不显示 |)"},
	}
	for _, tt := range tests {
		_, s := section(t, tt.in)
		if got := dump(s.Points); got != tt.want {
			t.Errorf("%s: points = %s, want %s", tt.name, got, tt.want)
		}
	}
	d, s := section(t, "- 甲 {60 秒} 与 {10 次}\n  - 乙 {x}\n")
	a := s.Points[0]
	if len(a.Values) != 2 || string(d.Text(a.Values[1])) != "10 次" || a.Text != "甲 {60 秒} 与 {10 次}\n" || a.Children[0].Text != "乙 {x}\n" {
		t.Errorf("values = %+v text = %q", a.Values, a.Text)
	}
	// 序号与缩进不计入条目哈希.
	_, s2 := section(t, "1. 前\n2. 甲 {60 秒} 与 {10 次}\n   - 乙 {x}\n")
	if got := s2.Points[1]; got.Hash != a.Hash || got.Marker != "2." {
		t.Errorf("hash %s != %s", got.Hash, a.Hash)
	}
}

// parts 把单元的顶层条目写成「部分:编号:首行」.
func parts(ps []*Point) []string {
	names := map[Part]string{PartIntro: "说明", PartView: "视图", PartRule: "规则", PartException: "例外", PartHeading: "小节"}
	var out []string
	for _, p := range ps {
		first, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
		s := names[p.Part] + ":" + first
		if p.Num > 0 {
			s = names[p.Part] + ":" + string(rune('0'+p.Num)) + ":" + first
		}
		out = append(out, s)
	}
	return out
}

func TestParts(t *testing.T) {
	tests := []struct {
		name, in string
		want     []string
	}{
		{"四部分", "说明。\n\n```sketch 图\n```\n\n- (1) 甲。\n- (2) 乙。\n\n例外：\n\n- 丙。\n", []string{"说明:说明。", "视图:```sketch 图", "规则:1:(1) 甲。", "规则:2:(2) 乙。", "例外:丙。"}},
		{"没有视图时第一个非段落是规则", "说明一。\n\n说明二。\n\n- 甲。\n\n段落规则。\n", []string{"说明:说明一。", "说明:说明二。", "规则:甲。", "规则:段落规则。"}},
		{"有序列表与表格可作视图", "1. 甲\n2. 乙\n\n- 规则\n", []string{"视图:甲", "视图:乙", "规则:规则"}},
		{"过渡做法不是视图", "```workaround 过渡 {until=\"上线\"}\n本地兜底\n```\n", []string{"规则:```workaround 过渡 {until=\"上线\"}"}},
		{"全角编号与右括号不算编号", "- （1） 甲\n- [1] 乙\n- (1)乙\n", []string{"规则:（1） 甲", "规则:[1] 乙", "规则:(1)乙"}},
	}
	for _, tt := range tests {
		_, s := section(t, tt.in)
		if got := parts(s.Points); !slices.Equal(got, tt.want) {
			t.Errorf("%s: parts = %q, want %q", tt.name, got, tt.want)
		}
	}
	_, s := section(t, "| 情况 | 结果 |\n|---|---|\n| (3) 甲 | 显示 |\n")
	if row := s.Points[0].Children[0]; !row.Row || row.Num != 3 || s.Points[0].Part != PartView {
		t.Errorf("table row = %+v", row)
	}
}

func TestUnits(t *testing.T) {
	d, s := section(t, "区块说明。\n\n### 甲 {#a}\n\n甲说明。\n\n```sketch 甲图\n```\n\n- 规则。\n\n### 乙\n\n- 规则。\n")
	type u struct {
		id, title string
		sub       bool
		n         int
		sketch    bool
	}
	var got []u
	for _, x := range s.Units {
		got = append(got, u{x.ID, x.Title, x.Sub, len(x.Points), x.Sketch() != nil})
	}
	want := []u{{"", "", false, 1, false}, {"a", "甲", true, 3, true}, {"", "乙", true, 1, false}}
	if !slices.Equal(got, want) {
		t.Errorf("units = %+v, want %+v", got, want)
	}
	if s.Sub("a") != s.Units[1] || s.Sub("") != nil || s.Sub("x") != nil {
		t.Error("Sub")
	}
	if got := parts(s.Units[1].Points); !slices.Equal(got, []string{"说明:甲说明。", "视图:```sketch 甲图", "规则:规则。"}) {
		t.Errorf("parts = %q", got)
	}
	// 小节标题条目的哈希覆盖小节全部内容.
	h := s.Points[1]
	if h.Part != PartHeading || h.Block.Title != "甲" || !strings.HasSuffix(string(d.Text(h.Span)), "- 规则。\n") {
		t.Errorf("heading = %+v %q", h, d.Text(h.Span))
	}
	_, plain := section(t, "- 规则。\n")
	if len(plain.Units) != 1 || plain.Units[0].Sub {
		t.Errorf("plain units = %+v", plain.Units)
	}
}

func TestValues(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"等待 {90} 秒，最多 {3 次}。\n", []string{"90", "3 次"}},
		{"`{1}` 与 \\{2} 不算。\n", nil},
		{"属性 {#x} 与 {a=\"b\"} 不算，空的 {} 与 { } 也不算。\n", nil},
		{"HTML <span title=\"{4}\">x</span> 不算，{5} 算。\n", []string{"5"}},
	}
	for _, tt := range tests {
		d, s := section(t, tt.in)
		var got []string
		for _, v := range s.Points[0].Values {
			got = append(got, string(d.Text(v)))
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("values(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	d, s := section(t, "| 项 | 值 |\n|---|---|\n| 间隔 | {60} |\n")
	if p := s.Points[0]; len(p.Values) != 0 || len(p.Children[0].Values) != 1 || string(d.Text(p.Children[0].Values[0])) != "60" {
		t.Errorf("table values = %+v", p)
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
		{"表格行", "| a | b |\n|---|---|\n| 1 | 2 |\n", "| a | b |\n|---|---|\n| 1 | 2 |\n| NEW | 3 |\n"},
		{"小节整体", "甲\n", "甲\n\n### NEW\n\n- 一\n"},
		{"小节中的规则", "### 一\n\n- 甲\n", "### 一\n\n- 甲\n- NEW\n"},
		{"下一个区块之前", "甲\n\n## 后 {#t}\n", "甲\n\nNEW\n\n## 后 {#t}\n"},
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
	d := mustParse(t, "---\nsections:\n  s:\n    confirmed_hash: \""+base.Full+"\"\n    pending: [\""+p.Children[0].Hash+"\", \""+p.Hash+"\"]\n---\n## 标题 {#s}\n- 甲\n- NEW\n  - 下级\n")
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
	// 小节中新增规则时只有这条规则待核对.
	_, so := section(t, "### 一\n\n- 甲\n")
	_, sc := section(t, "### 一\n\n- 甲\n- 新\n")
	if got := MarkPending(sc, so, nil); !slices.Equal(got, []string{find(sc.Points, "新").Hash}) {
		t.Errorf("小节: got %v (%s)", got, dump(sc.Points))
	}
}

func TestSetValueAndRemove(t *testing.T) {
	d, s := section(t, "- 间隔 {60 秒}，上限 {10 次}\n  - 细则\n\n后文\n")
	p := s.Points[0]
	raw, err := d.SetValue(p, 1, "10 次", "5 次")
	if err != nil || !strings.Contains(string(raw), "上限 {5 次}\n  - 细则") {
		t.Errorf("SetValue = %q, %v", raw, err)
	}
	for _, bad := range []struct {
		i        int
		old, new string
	}{{2, "", "x"}, {0, "旧值", "x"}, {0, "60 秒", " "}, {0, "60 秒", "a}b"}, {0, "60 秒", "a{b"}, {0, "60 秒", "a\nb"}, {0, "60 秒", "#x"}, {0, "60 秒", "a=b"}, {0, "60 秒", "a\\b"}} {
		if _, err := d.SetValue(p, bad.i, bad.old, bad.new); err == nil {
			t.Errorf("SetValue(%d, %q, %q) 应失败", bad.i, bad.old, bad.new)
		}
	}
	if got := string(d.Remove(s, p.Children[0])); got != "## 标题 {#s}\n- 间隔 {60 秒}，上限 {10 次}\n\n后文\n" {
		t.Errorf("Remove = %q", got)
	}
	if got := string(d.Remove(s, p)); got != "## 标题 {#s}\n\n后文\n" {
		t.Errorf("Remove = %q", got)
	}
}

func TestSetText(t *testing.T) {
	cases := []struct {
		name, body string
		path       []int
		text, want string
		fail       bool
	}{
		{name: "列表项保留标记与下级", body: "- (1) 甲\n  - 细则\n- 乙\n", path: []int{0}, text: "(1) 丙\n续行",
			want: "- (1) 丙\n  续行\n  - 细则\n- 乙\n"},
		{name: "有序列表的下级条目", body: "1. 甲\n   - 细则\n", path: []int{0, 0}, text: "新细则", want: "1. 甲\n   - 新细则\n"},
		{name: "段落", body: "说明文字\n第二行\n\n- 乙\n", path: []int{0}, text: "新的说明", want: "新的说明\n\n- 乙\n"},
		{name: "表格行", body: "| 列 | 值 |\n|---|---|\n| (1) a | b |\n", path: []int{0, 0}, text: "| (1) a | c |", want: "| 列 | 值 |\n|---|---|\n| (1) a | c |\n"},
		{name: "空行拒绝", body: "- 甲\n", path: []int{0}, text: "a\n\nb", fail: true},
		{name: "空文字拒绝", body: "- 甲\n", path: []int{0}, text: "  ", fail: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, s := section(t, c.body)
			chain := s.At(c.path)
			raw, err := d.SetText(chain[len(chain)-1], c.text)
			if c.fail {
				if err == nil {
					t.Fatalf("应失败, 得到 %q", raw)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := "## 标题 {#s}\n" + c.want; string(raw) != want {
				t.Fatalf("SetText = %q, 期望 %q", raw, want)
			}
		})
	}
}

func TestMove(t *testing.T) {
	cases := []struct {
		name, body string
		path       []int
		to         int
		want       string
		fail       bool
	}{
		{name: "下移并带着下级", body: "- 甲\n  - 细则\n- 乙\n- 丙\n", path: []int{0}, to: 2, want: "- 乙\n- 丙\n- 甲\n  - 细则\n"},
		{name: "有序列表序号留在原处", body: "1. 甲\n2. 乙\n", path: []int{1}, to: 0, want: "1. 乙\n2. 甲\n"},
		{name: "序号宽度不同时调整续行缩进", body: "9. 甲\n10. 乙\n    续行\n", path: []int{1}, to: 0, want: "9. 乙\n   续行\n10. 甲\n"},
		{name: "松散列表的空行留在原处", body: "- 甲\n\n- 乙\n", path: []int{1}, to: 0, want: "- 乙\n\n- 甲\n"},
		{name: "表格行", body: "| a |\n|---|\n| 1 |\n| 2 |\n", path: []int{0, 1}, to: 0, want: "| a |\n|---|\n| 2 |\n| 1 |\n"},
		{name: "不能移出列表", body: "说明\n\n- 甲\n- 乙\n", path: []int{1}, to: 0, fail: true},
		{name: "段落不能移动", body: "说明\n\n另一段\n", path: []int{0}, to: 1, fail: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, s := section(t, c.body)
			siblings := s.Points
			if len(c.path) > 1 {
				siblings = s.At(c.path[:len(c.path)-1])[len(c.path)-2].Children
			}
			raw, err := d.Move(siblings, c.path[len(c.path)-1], c.to)
			if c.fail {
				if err == nil {
					t.Fatalf("应失败, 得到 %q", raw)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := "## 标题 {#s}\n" + c.want; string(raw) != want {
				t.Fatalf("Move = %q, 期望 %q", raw, want)
			}
		})
	}
}
