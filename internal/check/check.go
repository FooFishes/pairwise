// Package check 实现语法与引用校验以及文件级联动兜底检查, 不依赖常驻进程.
package check

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Diagnostic 是带文件路径的校验结果.
type Diagnostic struct {
	doc.Diagnostic
	// Path 是相对工作树根目录的路径.
	Path string
}

// Options 控制校验范围.
type Options struct {
	// Strict 把警告视为错误.
	Strict bool
}

// Run 校验索引中的全部文档.
func Run(ix *repo.Index, opts Options) []Diagnostic {
	var out []Diagnostic
	for _, e := range ix.Entries {
		for _, d := range Doc(ix, e) {
			if opts.Strict {
				d.Severity = doc.SeverityError
			}
			out = append(out, Diagnostic{Diagnostic: d, Path: e.Rel})
		}
	}
	return out
}

// Doc 校验单份文档: 解析诊断、Frontmatter 字段与引用能否在索引中解析.
// e 可以是尚未写入索引的文档, 只用到 Kind、ID、Doc 与 Err. 结果按行号排序.
func Doc(ix *repo.Index, e *repo.Entry) []doc.Diagnostic {
	if e.Doc == nil {
		fix := fmt.Sprintf("执行 `pair show %s` 查看当前内容与 base, 再执行 `pair update %[1]s --base <hash> <<'EOF'` (或 `--file <doc.md>`) 以完整文档 (含 Frontmatter) 覆盖该文件", e.ID)
		return []doc.Diagnostic{{Severity: doc.SeverityError, Line: 1, Code: "parse-error", Message: e.Err.Error(), Fix: fix}}
	}
	c := &checker{ix: ix, self: e.ID, d: e.Doc, diags: slices.Clone(e.Doc.Diags),
		resubmit: fmt.Sprintf("执行 `pair show %s` 获取 base 后用 `pair update %[1]s --base <hash> <<'EOF'` (或 `--file <doc.md>`) 提交修正后的完整文档 (含 Frontmatter)", e.ID)}
	c.id(e)
	if e.Kind == doc.KindModule {
		c.scope()
	}
	c.refs()
	c.sections(e.ID)
	return c.sorted()
}

// Card 校验 ask 的决策卡片: 正文的解析诊断与引用, 必须含 pw:compare 容器;
// targets 与 defaultOption 可省略, 非空时 targets 必须是可解析的 module#sec, defaultOption 必须是 pw:compare 中的方案.
// 卡片只有正文, Line 为正文中的行号, Frontmatter 字段的问题记在第 1 行.
func Card(ix *repo.Index, body *doc.Document, targets []string, defaultOption string) []doc.Diagnostic {
	c := &checker{ix: ix, d: body, diags: slices.Clone(body.Diags), resubmit: "修改后重新执行 `pair ask`"}
	c.refs()
	c.targets(targets)
	c.options(defaultOption)
	return c.sorted()
}

type checker struct {
	ix *repo.Index
	// self 是被校验文档的 ID, 指向它的引用按 d 解析; 决策卡片为空.
	self  string
	d     *doc.Document
	diags []doc.Diagnostic
	// resubmit 是修正后重新提交的命令, 附在每条修复指引末尾.
	resubmit string
}

func (c *checker) add(sev doc.Severity, line int, code, msg, fix string) {
	c.diags = append(c.diags, doc.Diagnostic{Severity: sev, Line: line, Code: code, Message: msg, Fix: fix})
}

func (c *checker) sorted() []doc.Diagnostic {
	slices.SortStableFunc(c.diags, func(a, b doc.Diagnostic) int { return cmp.Compare(a.Line, b.Line) })
	return c.diags
}

func (c *checker) refs() {
	for _, r := range c.d.Refs {
		if reason, fix := c.resolve(r.Target); reason != "" {
			c.add(doc.SeverityError, r.Line, "unresolved-ref",
				fmt.Sprintf("引用 `@%s` 无法解析: %s", r.Target, reason),
				fix+", 并修正该引用; "+c.resubmit)
		}
	}
}

// frontLine 返回沿 keys 逐层找到的最深一个 Frontmatter 键所在的行号, 一个都找不到时返回 1.
func (c *checker) frontLine(keys ...string) int {
	line, n := 1, c.d.Front.Node
	for _, k := range keys {
		i := 0
		for i+1 < len(n.Content) && n.Content[i].Value != k {
			i += 2
		}
		if i+1 >= len(n.Content) {
			break
		}
		// Frontmatter 文本从文件第 2 行开始.
		line, n = n.Content[i].Line+1, n.Content[i+1]
	}
	return line
}

// id 校验 Frontmatter id 与文件名一致, 以及模块与流程共享命名空间中没有同名文档.
func (c *checker) id(e *repo.Entry) {
	switch fid := c.d.Front.ID; {
	case fid == "":
		c.add(doc.SeverityError, 1, "missing-id", "Frontmatter 缺少 id",
			fmt.Sprintf("在 Frontmatter 补上 `id: %s`; %s", e.ID, c.resubmit))
	case fid != e.ID:
		c.add(doc.SeverityError, c.frontLine("id"), "id-mismatch",
			fmt.Sprintf("Frontmatter id「%s」与文件名「%s.md」不一致", fid, e.ID),
			fmt.Sprintf("把 Frontmatter 改为 `id: %s`; %s", e.ID, c.resubmit))
	}
	// Index.Doc 优先返回模块, 冲突记在流程一侧.
	if o := c.ix.Doc(e.ID); o != nil && o.Kind != e.Kind {
		c.add(doc.SeverityError, 1, "duplicate-doc-id",
			fmt.Sprintf("文档 ID「%s」已被 %s 使用, 模块与流程共享同一命名空间", e.ID, o.Rel),
			fmt.Sprintf("执行 `pair update <新 id> --kind %s <<'EOF'` (或 `--file <doc.md>`) 以新 ID 重建该文档, 同步全部 `@%s#...` 引用后删除原文件", e.Kind, e.ID))
	}
}

// scope 校验模块的 scope 非空且每项都是合法的 Glob.
func (c *checker) scope() {
	line := c.frontLine("scope")
	if len(c.d.Front.Scope) == 0 {
		c.add(doc.SeverityError, line, "missing-scope", fmt.Sprintf("模块「%s」缺少 scope", c.self),
			fmt.Sprintf("在 Frontmatter 补上关联源码的 Glob 列表, 如 `scope: [\"src/%s/**\"]`; %s", c.self, c.resubmit))
	}
	for _, g := range c.d.Front.Scope {
		if !doublestar.ValidatePattern(g) {
			c.add(doc.SeverityError, line, "invalid-scope", fmt.Sprintf("scope 中的 %q 不是合法的 Glob", g),
				"按 doublestar 语法修正, 如 `src/**/*.go`; "+c.resubmit)
		}
	}
}

// targets 校验决策卡片的 targets: 每项都是指向 ## 区块的规范 module#sec 且可解析.
func (c *checker) targets(targets []string) {
	for _, s := range targets {
		t, err := doc.ParseTarget(s)
		if err == nil && (t.Section == "" || t.Item != "" || t.String() != s) {
			err = fmt.Errorf("targets 中的 `%s` 不是 module#sec 形式的区块路径", s)
		}
		if err != nil {
			c.add(doc.SeverityError, 1, "invalid-target", err.Error(), "改为不带 @ 的 `module#sec`, 其中 sec 是 ## 区块的 ID; "+c.resubmit)
			continue
		}
		if o := c.ix.Doc(t.Doc); o != nil && o.Doc != nil && o.Doc.Section(t.Section) == nil && o.Doc.Container(t.Section) != nil {
			c.add(doc.SeverityError, 1, "invalid-target",
				fmt.Sprintf("targets 中的 `%s` 指向容器而不是 ## 区块", s),
				fmt.Sprintf("改为容器所在区块的路径 (执行 `pair show %s` 查看区块 ID); %s", t.Doc, c.resubmit))
			continue
		}
		if reason, fix := c.resolve(t); reason != "" {
			c.add(doc.SeverityError, 1, "unresolved-target",
				fmt.Sprintf("targets 中的 `%s` 无法解析: %s", s, reason),
				fix+", 并修正该目标; "+c.resubmit)
		}
	}
}

// options 校验决策卡片含 pw:compare 容器, 且非空的 defaultOption 是其中的方案.
func (c *checker) options(defaultOption string) {
	var options []string
	compares := 0
	blocks := slices.Clone(c.d.PreambleBlocks)
	for _, s := range c.d.Sections {
		blocks = append(blocks, s.Blocks...)
	}
	for _, b := range blocks {
		if b.Kind != doc.BlockCompare {
			continue
		}
		compares++
		for _, it := range b.Items {
			if it.ID != "" {
				options = append(options, it.ID)
			}
		}
	}
	if compares == 0 {
		c.add(doc.SeverityError, 1, "missing-compare", "决策卡片缺少 pw:compare 方案对比容器",
			"用 `<!-- pw:compare id=\"options\" -->` 与 `<!-- /pw:compare -->` 包裹各候选方案, "+
				"每个方案以 `#### 方案 A <!-- #opt-a -->` 开始; "+c.resubmit)
		return
	}
	if defaultOption != "" && !slices.Contains(options, defaultOption) {
		c.add(doc.SeverityError, 1, "invalid-default-option",
			fmt.Sprintf("default_option「%s」不是 pw:compare 中的方案", defaultOption),
			fmt.Sprintf("把 default_option 改为已有方案的 ID (可选值: %s) 或省略; %s", strings.Join(options, ", "), c.resubmit))
	}
}

// resolve 在模块与流程命名空间中解析定位路径, 无法解析时返回原因与修复指引.
// 指向自身的路径按本文档解析, 使尚未写入索引的新文档也能引用自己的区块.
func (c *checker) resolve(t doc.Target) (reason, fix string) {
	d := c.d
	if c.self == "" || t.Doc != c.self {
		o := c.ix.Doc(t.Doc)
		if o == nil {
			return fmt.Sprintf("模块或流程「%s」不存在", t.Doc), "执行 `pair list` 查看已有的模块与流程 ID"
		}
		// 目标文件无法解析时已在其自身报错, 这里不重复.
		if o.Doc == nil {
			return "", ""
		}
		d = o.Doc
	}
	show := fmt.Sprintf("执行 `pair show %s` 查看可引用的区块与容器 ID", t.Doc)
	switch {
	case t.Section == "":
	case t.Item == "":
		if d.Section(t.Section) == nil && d.Container(t.Section) == nil {
			return fmt.Sprintf("「%s」中没有区块或顶层容器「%s」", t.Doc, t.Section), show
		}
	case d.Container(t.Section) == nil:
		return fmt.Sprintf("「%s」中没有容器「%s」", t.Doc, t.Section), show
	case d.Item(t.Section, t.Item) == nil:
		return fmt.Sprintf("容器「%s#%s」中没有子项「%s」", t.Doc, t.Section, t.Item), show
	}
	return "", ""
}

// sections 校验 sections 元数据: 指向不存在区块时报警告, 同一区块内假设 id 缺失或重复时报错.
func (c *checker) sections(docID string) {
	for _, id := range c.d.Front.SectionOrder {
		line := c.frontLine("sections", id)
		if c.d.Section(id) == nil {
			c.add(doc.SeverityWarning, line, "stale-meta",
				fmt.Sprintf("Frontmatter sections 中的「%s」没有对应的区块", id),
				fmt.Sprintf("锚点被改名或区块被误删时, 恢复锚点为 `<!-- #%s -->` 的区块; %s", id, c.resubmit))
		}
		m := c.d.Front.Sections[id]
		if m == nil {
			continue
		}
		fix := fmt.Sprintf("执行 `pair show %s#%s` 获取 base 后, 用以只含 `assumptions:` 的 Frontmatter 开头的区块输入执行 "+
			"`pair update %[1]s#%[2]s --base <hash>` 整体改写假设列表", docID, id)
		seen := map[string]bool{}
		for _, a := range m.Assumptions {
			switch {
			case a.ID == "":
				c.add(doc.SeverityError, line, "missing-assumption-id",
					fmt.Sprintf("区块「%s」的假设「%s」缺少 id", id, a.Text), "为该假设补上区块内唯一的短 ID; "+fix)
			case seen[a.ID]:
				c.add(doc.SeverityError, line, "duplicate-assumption",
					fmt.Sprintf("区块「%s」内假设 id「%s」重复", id, a.ID), "为其中一条假设改用区块内唯一的短 ID; "+fix)
			}
			seen[a.ID] = true
		}
	}
}

// DiffOptions 控制 check --diff 的比较范围.
type DiffOptions struct {
	// BaseRef 为空时检查暂存区, 否则检查 BaseRef...HEAD.
	BaseRef string
}

// Missing 是源码有改动但模块文档未更新的模块.
type Missing struct {
	DocID string
	// Path 是模块文档相对路径.
	Path string
	// Files 是命中该模块 scope 的改动源码.
	Files []string
}

// DiffResult 是 check --diff 的结果.
type DiffResult struct {
	// Changed 是排除 .pair/ 与 ignore_globs 后的改动源码.
	Changed []string
	// Missing 按首个命中的改动源码排序.
	Missing []Missing
}

// Diff 找出改动源码命中 scope 但对应模块文档未改动的模块.
func Diff(ctx context.Context, r *repo.Repo, ix *repo.Index, opts DiffOptions) (*DiffResult, error) {
	files, err := r.Git.ChangedFiles(ctx, opts.BaseRef == "", opts.BaseRef)
	if err != nil {
		return nil, err
	}
	touched := make(map[string]bool, len(files))
	for _, f := range files {
		touched[f] = true
	}
	res := &DiffResult{}
	for _, f := range files {
		if r.Ignored(f) {
			continue
		}
		res.Changed = append(res.Changed, f)
		for _, e := range ix.ModulesFor(f) {
			if touched[e.Rel] {
				continue
			}
			i := slices.IndexFunc(res.Missing, func(m Missing) bool { return m.DocID == e.ID })
			if i < 0 {
				i = len(res.Missing)
				res.Missing = append(res.Missing, Missing{DocID: e.ID, Path: e.Rel})
			}
			res.Missing[i].Files = append(res.Missing[i].Files, f)
		}
	}
	return res, nil
}
