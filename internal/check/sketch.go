package check

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

var (
	// sketchNumRe 匹配草图元素上的编号属性 n="3".
	sketchNumRe = regexp.MustCompile(`\sn="(\d+)"`)
	// sketchRootRe 匹配草图文件的根元素 <sketch>.
	sketchRootRe = regexp.MustCompile(`(?s)^<sketch(?:\s[^>]*)?>.*</sketch>$`)
	// wideNumRe 匹配以全角括号写的编号.
	wideNumRe = regexp.MustCompile(`^[ \t]*\|?[ \t]*（\d+）`)
	// deepHeadingRe 匹配 #### 及更低的标题.
	deepHeadingRe = regexp.MustCompile(`^#{4,6}(?:[ \t]|$)`)
)

// units 校验说明、视图、规则、例外四部分的写法, 以及草图引用、草图文件与规则编号的对应.
func (c *checker) units() {
	for _, s := range c.d.Sections {
		subs := len(s.Units) > 0 && s.Units[len(s.Units)-1].Sub
		for _, u := range s.Units {
			c.unit(s, u, subs)
		}
		c.walk(s.Points, false)
	}
}

func (c *checker) unit(s *doc.Section, u *doc.Unit, subs bool) {
	place := fmt.Sprintf("区块「%s」", s.Title)
	if u.Sub {
		place = fmt.Sprintf("小节「%s」", u.Title)
	}
	var views []*doc.Point
	intro, rules := false, false
	for _, p := range u.Points {
		switch p.Block.Kind {
		case doc.BlockSketch, doc.BlockCompare, doc.BlockScenarios:
			views = append(views, p)
		}
		intro = intro || p.Part == doc.PartIntro
		rules = rules || p.Part == doc.PartRule
		if !u.Sub && subs && (p.Part == doc.PartView || p.Part == doc.PartRule) {
			c.add(doc.SeverityError, p.Line, "content-before-subsection",
				fmt.Sprintf("区块「%s」有小节，第一个 ### 之前只能写区块的说明", s.Title),
				"把这段视图或规则移进它所属的 ### 小节；"+c.resubmit)
		}
	}
	if len(views) > 1 {
		c.add(doc.SeverityError, views[1].Line, "multiple-views",
			fmt.Sprintf("%s有 %d 个视图（sketch、compare、scenarios），一个单元只能有一个", place, len(views)),
			"保留一个视图；其余内容拆成 ### 小节，每个小节一个视图；"+c.resubmit)
	}
	switch {
	case !u.Sub && subs:
		if !intro {
			c.add(doc.SeverityWarning, s.Line, "missing-intro", fmt.Sprintf("%s缺少说明", place),
				"在标题之后、第一个 ### 之前用一段话说明这个区块；"+c.resubmit)
		}
	case !intro || !rules:
		line := u.Line
		if line == 0 {
			line = s.Line
		}
		part, code := "说明", "missing-intro"
		if intro {
			part, code = "规则", "missing-rules"
		}
		c.add(doc.SeverityWarning, line, code, fmt.Sprintf("%s缺少%s", place, part),
			"每个单元依次写说明、视图（可省略）、规则、例外（可省略）；"+c.resubmit)
	}
	sk := u.Sketch()
	if sk == nil {
		return
	}
	if u.Sub && u.ID == "" {
		c.add(doc.SeverityError, sk.Line, "sketch-anchor",
			fmt.Sprintf("小节「%s」有草图，但标题缺少锚点", u.Title),
			fmt.Sprintf("在小节标题末尾补充锚点，例如 `### %s {#<id>}`；%s", u.Title, c.resubmit))
		return
	}
	if c.self == "" || s.ID == "" {
		return
	}
	key := s.ID
	if u.Sub {
		key += "/" + u.ID
	}
	rel := doc.SketchPath(c.self, key)
	raw, ok := c.ix.Artifacts[rel]
	if !ok {
		c.add(doc.SeverityError, sk.Line, "missing-sketch",
			fmt.Sprintf("草图「%s」的文件 .pair/%s 不存在", sk.Title, rel),
			fmt.Sprintf("执行 `pair update %s#%s --sketch %s --base <hash>` 写入草图，或去掉引用", c.self, s.ID, sketchArg(s.ID, key)))
		return
	}
	nums := map[int]bool{}
	for _, m := range sketchNumRe.FindAllStringSubmatch(string(raw), -1) {
		n, _ := strconv.Atoi(m[1])
		nums[n] = true
	}
	var walk func(ps []*doc.Point)
	walk = func(ps []*doc.Point) {
		for _, p := range ps {
			if p.Num > 0 && !nums[p.Num] {
				c.add(doc.SeverityError, p.Line, "unknown-number",
					fmt.Sprintf("编号 (%d) 在草图 .pair/%s 中不存在", p.Num, rel),
					fmt.Sprintf("在草图对应的元素上加 `n=\"%d\"`，或去掉规则开头的编号；执行 `pair show %s#%s --sketch` 读取草图，再执行 `pair update %[2]s#%[3]s --sketch %s --base <hash>` 交回", p.Num, c.self, s.ID, sketchArg(s.ID, key)))
			}
			walk(p.Children)
		}
	}
	walk(u.Points)
}

// sketchArg 返回区块目标下交回草图的参数写法.
func sketchArg(sec, key string) string {
	if key == sec {
		return "<文件>"
	}
	return key + "=<文件>"
}

// walk 校验条目的写法: 规则编号的括号、以 ) 为标记的有序列表、过深的标题, 以及已由草图取代的图. rule 标记条目位于规则部分.
func (c *checker) walk(ps []*doc.Point, rule bool) {
	for _, p := range ps {
		inRule := rule || p.Part == doc.PartRule || p.Part == doc.PartException
		if p.Part == doc.PartHeading {
			c.walk(p.Children, false)
			continue
		}
		if inRule && strings.HasSuffix(p.Marker, ")") {
			c.add(doc.SeverityWarning, p.Line, "paren-list",
				fmt.Sprintf("规则写成了以 ) 为标记的有序列表「%s」，可能漏写了编号的左括号", p.Marker),
				fmt.Sprintf("编号写成 `- (%s 规则`；视图中的有序列表用 `1.` 作为标记；%s", p.Marker, c.resubmit))
		}
		if (inRule || p.Row) && wideNumRe.MatchString(p.Text) {
			c.add(doc.SeverityWarning, p.Line, "wide-number", "编号用了全角括号",
				"编号写成半角括号加数字再加一个空格，例如 `(3) `；"+c.resubmit)
		}
		if p.Block.Kind == doc.BlockMarkdown && deepHeadingRe.MatchString(p.Text) {
			c.add(doc.SeverityWarning, p.Line, "deep-heading", "#### 及更低的标题只用于 compare 与 scenarios 块中的方案与场景",
				"区块内的分段用 ### 小节；方案与场景写进 ```` ```compare ```` 或 ```` ```scenarios ```` 块；"+c.resubmit)
		}
		if p.Block.Kind == doc.BlockMermaid && !strings.HasPrefix(strings.TrimSpace(p.Block.Code), "sequenceDiagram") {
			c.add(doc.SeverityWarning, p.Line, "legacy-diagram", "mermaid 只用于多个角色之间有分叉的时序图（sequenceDiagram）",
				"把界面、去向与状态画成草图，以 ```` ```sketch <标题> ```` 引用；"+c.resubmit)
		}
		c.walk(p.Children, inRule)
	}
}

// artifacts 校验 .pair/artifacts/ 中的草图文件: 根元素、冲突与是否被引用. 结果以草图文件为路径.
func artifacts(ix *repo.Index) []Diagnostic {
	refs := map[string]bool{}
	for _, e := range ix.Entries {
		if e.Doc == nil {
			continue
		}
		for _, r := range e.Doc.Sketches() {
			refs[doc.SketchPath(e.ID, r.Key)] = true
		}
	}
	keys := make([]string, 0, len(ix.Artifacts))
	for k := range ix.Artifacts {
		keys = append(keys, k)
	}
	for k := range ix.Unmerged {
		if _, ok := ix.Artifacts[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []Diagnostic
	add := func(rel string, sev doc.Severity, code, msg, fix string) {
		out = append(out, Diagnostic{Path: repo.Dir + "/" + rel, Diagnostic: doc.Diagnostic{Severity: sev, Line: 1, Code: code, Message: msg, Fix: fix}})
	}
	for _, rel := range keys {
		path := repo.Dir + "/" + rel
		raw, exists := ix.Artifacts[rel]
		switch {
		case ix.Unmerged[rel]:
			add(rel, doc.SeverityError, "sketch-unmerged",
				fmt.Sprintf("草图 %s 有未解决的合并冲突，工作树中保留的是 HEAD 的版本", path),
				fmt.Sprintf("执行 `git checkout --ours %s` 保留 HEAD 的版本，或 `git checkout --theirs %[1]s` 改用另一侧的版本，也可以手动编辑；再执行 `git add %[1]s`", path))
			continue
		case !exists:
			continue
		case doc.HasMarkers(raw):
			add(rel, doc.SeverityError, "sketch-conflict-markers",
				fmt.Sprintf("草图 %s 中有冲突标记", path),
				fmt.Sprintf("执行 `pair init` 注册草图的合并驱动，再手动合并 %s 中 <<<<<<< 与 >>>>>>> 之间的两侧内容并删除冲突标记行", path))
			continue
		}
		if !sketchRootRe.Match([]byte(strings.TrimSpace(string(raw)))) {
			add(rel, doc.SeverityError, "sketch-root",
				fmt.Sprintf("草图 %s 的根元素不是 <sketch>", path),
				"把草图写成 `<sketch>…</sketch>` 包住的一段 HTML，不写 `<html>` 与 `<body>`；通过 `pair update <doc#sec> --sketch <文件> --base <hash>` 交回")
		}
		if !refs[rel] {
			add(rel, doc.SeverityWarning, "unreferenced-sketch",
				fmt.Sprintf("草图 %s 没有被引用：对应的文档、区块或小节不存在，或单元里没有草图引用", path),
				fmt.Sprintf("不再需要时执行 `git rm %s`（未提交的文件直接删除）；仍需要时在对应单元加入引用 ```` ```sketch <标题> ````", path))
		}
	}
	return out
}
