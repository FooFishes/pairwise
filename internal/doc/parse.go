package doc

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const idPattern = `[A-Za-z0-9_-]+`

var (
	idRe     = regexp.MustCompile(`^` + idPattern + `$`)
	atxRe    = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	anchorRe = regexp.MustCompile(`^(.*?)[ \t]*\{#(` + idPattern + `)\}$`)
	// infoRe 把带类型的块的首行信息切成类型、标题与花括号中的属性.
	infoRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*)(?:[ \t]+(.*?))?[ \t]*(?:\{([^{}]*)\})?[ \t]*$`)
	// attrRe 匹配属性中的 #id 与 key="value".
	attrRe = regexp.MustCompile(`#(` + idPattern + `)|([A-Za-z][A-Za-z0-9-]*)="([^"]*)"`)
	refRe  = regexp.MustCompile(`@(` + idPattern + `)(?:#(` + idPattern + `)(?:/(` + idPattern + `))?)?`)
	// openFenceRe 匹配带信息串的围栏开始行, 用于发现外层反引号不够的带类型的块.
	openFenceRe = regexp.MustCompile("^ {0,3}(`{3,})[ \t]*[^`\\s]")
)

// typedKinds 是带类型的块的类型名.
var typedKinds = map[string]BlockKind{
	"compare":    BlockCompare,
	"scenarios":  BlockScenarios,
	"workaround": BlockWorkaround,
	"sketch":     BlockSketch,
}

// KindName 返回带类型的块的类型名, 其他种类返回空.
func KindName(k BlockKind) string {
	for name, v := range typedKinds {
		if v == k {
			return name
		}
	}
	return ""
}

// node 是文档级 AST 子节点及其在 Raw 中的行区间, end 是下一个兄弟节点的行首.
type node struct {
	n          ast.Node
	start, end int
}

type parser struct {
	d *Document
	// src 是本次解析的原文片段, goldmark 的偏移都相对它, 加上 off 即为 Raw 中的偏移.
	// 正文的解析器从 Frontmatter 之后开始; 带类型的块的内容另起一个解析器.
	src        []byte
	off        int
	lineStarts []int
	// ids 是文件级命名空间中已出现的 ID 及其行号.
	ids map[string]int
}

func newParser(d *Document) *parser {
	p := &parser{d: d, src: d.Raw[d.FrontEnd:], off: d.FrontEnd, lineStarts: []int{0}, ids: map[string]int{}}
	for i, c := range d.Raw {
		if c == '\n' {
			p.lineStarts = append(p.lineStarts, i+1)
		}
	}
	return p
}

// sub 返回解析 Raw 中 s 区间的解析器, 与 p 共用行号与 ID 命名空间.
func (p *parser) sub(s Span) *parser {
	return &parser{d: p.d, src: p.d.Raw[s.Start:s.End], off: s.Start, lineStarts: p.lineStarts, ids: p.ids}
}

// nodes 解析 src, 返回文档级节点及其行区间, 最后一个节点延伸到 end.
func (p *parser) nodes(end int) (ast.Node, []node) {
	root := goldmark.New().Parser().Parse(text.NewReader(p.src))
	var out []node
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		out = append(out, node{n: n, start: p.lineStart(p.off + n.Pos())})
	}
	for i := range out {
		out[i].end = end
		if i+1 < len(out) {
			out[i].end = out[i+1].start
		}
	}
	return root, out
}

func (p *parser) parse() {
	d := p.d
	root, nodes := p.nodes(len(d.Raw))
	var heads []int
	for i, n := range nodes {
		if p.headingLevel(n) == 2 {
			heads = append(heads, i)
		}
	}
	pre := nodes
	d.Preamble = Span{d.FrontEnd, len(d.Raw)}
	if len(heads) > 0 {
		pre, d.Preamble.End = nodes[:heads[0]], nodes[heads[0]].start
	}
	for _, n := range pre {
		if h, ok := n.n.(*ast.Heading); ok && h.Level == 1 {
			d.Title, _ = p.heading(h)
			break
		}
	}
	d.PreambleBlocks = p.blocks(pre, d.Preamble, true)
	for k, hi := range heads {
		next, end := len(nodes), len(d.Raw)
		if k+1 < len(heads) {
			next, end = heads[k+1], nodes[heads[k+1]].start
		}
		h := nodes[hi]
		s := &Section{Span: Span{h.start, end}, Body: Span{p.lineEnd(h.start), end}, Line: p.lineNo(h.start)}
		s.Title, s.ID = p.heading(h.n)
		if s.ID == "" {
			p.diag(SeverityError, s.Line, "missing-anchor",
				fmt.Sprintf("二级标题「%s」缺少锚点", s.Title),
				fmt.Sprintf("在标题行末尾补充锚点，例如 `## %s {#<id>}`（id 仅支持字母、数字、- 与 _）", s.Title))
		} else {
			p.claim(s.ID, s.Line)
		}
		s.Blocks = p.blocks(nodes[hi+1:next], s.Body, true)
		s.Points, s.Units = p.points(nodes[hi+1:next], s.Blocks)
		s.Full = Hash(d.Text(s.Span))
		s.Hash = s.Full
		if m := d.Meta(s.ID); m != nil && len(m.Pending) > 0 {
			s.Hash = d.HashWith(s, m.Pending)
		}
		d.Sections = append(d.Sections, s)
	}
	p.refs(root)
}

// blocks 把区间内的文档级节点切成 Blocks; typed 为假时不识别带类型的块 (用于方案与场景的正文).
func (p *parser) blocks(nodes []node, region Span, typed bool) []Block {
	var out []Block
	md := -1
	flush := func(end int) {
		if md >= 0 {
			if s := p.trimBlank(Span{md, end}); s.Start < s.End {
				out = append(out, Block{Kind: BlockMarkdown, Span: s, Line: p.lineNo(s.Start)})
			}
		}
		md = -1
	}
	for _, n := range nodes {
		b, ok := p.code(n)
		if !ok && typed {
			b, ok = p.typed(n)
		}
		if ok {
			flush(n.start)
			out = append(out, b)
			continue
		}
		if md < 0 {
			md = n.start
		}
	}
	flush(region.End)
	return out
}

// fence 返回围栏代码块的信息串与内容区间; 内容为空时区间起止相同.
func (p *parser) fence(n node, fc *ast.FencedCodeBlock) (info string, body Span) {
	if fc.Info != nil {
		info = strings.TrimSpace(string(fc.Info.Segment.Value(p.src)))
	}
	at := p.lineEnd(n.start)
	body = Span{at, at}
	if l := fc.Lines(); l.Len() > 0 {
		body = Span{p.lineStart(p.off + l.At(0).Start), p.lineEnd(p.off + l.At(l.Len()-1).Start)}
	}
	return info, body
}

// code 识别 mermaid 围栏代码块.
func (p *parser) code(n node) (Block, bool) {
	fc, ok := n.n.(*ast.FencedCodeBlock)
	if !ok {
		return Block{}, false
	}
	var code strings.Builder
	for i := 0; i < fc.Lines().Len(); i++ {
		seg := fc.Lines().At(i)
		code.Write(seg.Value(p.src))
	}
	b := Block{Span: p.trimBlank(Span{n.start, n.end}), Code: code.String(), Line: p.lineNo(n.start)}
	if string(fc.Language(p.src)) != "mermaid" {
		return Block{}, false
	}
	b.Kind = BlockMermaid
	return b, true
}

// typed 识别带类型的块: 首行为 ```类型 标题 {#id 属性="值"} 的围栏代码块.
func (p *parser) typed(n node) (Block, bool) {
	fc, ok := n.n.(*ast.FencedCodeBlock)
	if !ok {
		return Block{}, false
	}
	info, body := p.fence(n, fc)
	m := infoRe.FindStringSubmatch(info)
	if m == nil {
		return Block{}, false
	}
	line := p.lineNo(n.start)
	kind, known := typedKinds[m[1]]
	if !known {
		// 只有写了花括号属性的围栏才是带类型的块, 其余是普通的代码示例.
		if strings.Contains(info, "{") {
			p.diag(SeverityError, line, "unknown-type",
				fmt.Sprintf("带类型的块的类型「%s」不认识", m[1]),
				"类型只能是 compare、scenarios、workaround 或 sketch；普通代码示例去掉首行的花括号属性")
		}
		return Block{}, false
	}
	b := Block{Kind: kind, Span: p.trimBlank(Span{n.start, n.end}), Body: body, Title: m[2], Line: line}
	for _, a := range attrRe.FindAllStringSubmatch(m[3], -1) {
		switch {
		case a[1] != "":
			b.ID = a[1]
		case a[2] == "until":
			b.Condition = strings.TrimSpace(a[3])
		}
	}
	if b.ID != "" {
		p.claim(b.ID, line)
	}
	p.fenceDepth(b, fc)
	switch kind {
	case BlockSketch:
		if len(bytes.TrimSpace(p.d.Text(body))) > 0 {
			p.diag(SeverityError, line, "sketch-content",
				fmt.Sprintf("草图引用「%s」的内容不为空", b.Title),
				"草图的源码不写在文档里：引用只保留首尾两行，草图通过 `pair update <doc#sec> --sketch <file>` 写入 .pair/artifacts/")
		}
	case BlockWorkaround:
		if b.Condition == "" {
			p.diag(SeverityWarning, line, "missing-condition",
				fmt.Sprintf("过渡做法「%s」缺少解除条件", b.Title),
				"在首行写明解除条件，例如 ```` ```workaround 标题 {until=\"<条件>\"} ````")
		}
	default:
		b.Items = p.sub(body).items(b)
	}
	return b, true
}

// fenceDepth 报告内容里出现了与外层一样长的开始围栏: 这样的内容会提前结束外层的块.
func (p *parser) fenceDepth(b Block, fc *ast.FencedCodeBlock) {
	first := bytes.TrimLeft(p.d.Raw[b.Span.Start:p.lineEnd(b.Span.Start)], " ")
	outer := len(first) - len(bytes.TrimLeft(first, "`"))
	for i := 0; i < fc.Lines().Len(); i++ {
		seg := fc.Lines().At(i)
		if m := openFenceRe.FindSubmatch(seg.Value(p.src)); m != nil && len(m[1]) >= outer {
			p.diag(SeverityError, b.Line, "shallow-fence",
				fmt.Sprintf("「%s」块的内容含有 %d 个反引号的代码块，外层的 %d 个反引号会被提前结束", KindName(b.Kind), len(m[1]), outer),
				fmt.Sprintf("外层改用 %d 个反引号：首行写成 `%s%s %s`，末行写成 `%[2]s`", len(m[1])+1, strings.Repeat("`", len(m[1])+1), KindName(b.Kind), b.Title))
			return
		}
	}
}

// items 解析 compare 与 scenarios 块的内容: 以 #### 标题 {#id} 分隔方案或场景.
func (p *parser) items(b Block) []Item {
	_, inner := p.nodes(p.off + len(p.src))
	var heads []int
	for i, n := range inner {
		if p.headingLevel(n) == 4 {
			heads = append(heads, i)
		}
	}
	name := KindName(b.Kind)
	var out []Item
	seen := map[string]bool{}
	for k, hi := range heads {
		next, end := len(inner), p.off+len(p.src)
		if k+1 < len(heads) {
			next, end = heads[k+1], inner[heads[k+1]].start
		}
		h := inner[hi]
		it := Item{Span: Span{h.start, end}, Body: Span{p.lineEnd(h.start), end}, Line: p.lineNo(h.start)}
		it.Title, it.ID = p.heading(h.n)
		switch {
		case it.ID == "":
			p.diag(SeverityError, it.Line, "missing-item-anchor",
				fmt.Sprintf("「%s」块「%s」的子项「%s」缺少锚点", name, b.Title, it.Title),
				fmt.Sprintf("在标题行末尾补充锚点，例如 `#### %s {#<id>}`", it.Title))
		case seen[it.ID]:
			p.diag(SeverityError, it.Line, "duplicate-item",
				fmt.Sprintf("「%s」块「%s」内的子项 ID「%s」重复", name, b.Title, it.ID),
				"为其中一个子项改用块内唯一的 ID")
		}
		seen[it.ID] = true
		it.Blocks = p.blocks(inner[hi+1:next], it.Body, false)
		out = append(out, it)
	}
	return out
}

// refs 在正文中查找引用, 跳过代码块、行内代码与 HTML. 方案对比、场景与过渡做法的内容是 Markdown, 另行查找.
func (p *parser) refs(root ast.Node) {
	excl, inner := p.scan(root)
	d := p.d
	for _, m := range refRe.FindAllSubmatchIndex(p.src, -1) {
		if m[0] > 0 && isAlnum(p.src[m[0]-1]) || overlaps(excl, m[0], m[1]) {
			continue
		}
		t := Target{Doc: string(p.src[m[2]:m[3]])}
		if m[4] >= 0 {
			t.Section = string(p.src[m[4]:m[5]])
		}
		if m[6] >= 0 {
			t.Item = string(p.src[m[6]:m[7]])
		}
		at := p.off + m[0]
		r := Ref{Target: t, Line: p.lineNo(at), Span: Span{at, p.off + m[1]}}
		d.Refs = append(d.Refs, r)
		if i := sort.Search(len(d.Sections), func(i int) bool { return d.Sections[i].Span.Start > at }); i > 0 && d.Sections[i-1].Span.End > at {
			d.Sections[i-1].Refs = append(d.Sections[i-1].Refs, r)
		}
	}
	for _, s := range inner {
		sp := p.sub(s)
		r, _ := sp.nodes(s.End)
		sp.refs(r)
	}
}

// scan 返回正文中不按 Markdown 文字处理的区间 (代码块、行内代码、HTML 与围栏首行, 相对 src),
// 以及内容是 Markdown 的带类型的块 (方案对比、场景、过渡做法) 的内容区间 (相对 Raw).
func (p *parser) scan(root ast.Node) (excl, inner []Span) {
	add := func(s, e int) { excl = append(excl, Span{s, e}) }
	addLines := func(n ast.Node) {
		for i := 0; i < n.Lines().Len(); i++ {
			add(n.Lines().At(i).Start, n.Lines().At(i).Stop)
		}
	}
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.FencedCodeBlock:
			addLines(n)
			if n.Info != nil {
				add(n.Info.Segment.Start, n.Info.Segment.Stop)
				if m := infoRe.FindStringSubmatch(strings.TrimSpace(string(p.src[n.Info.Segment.Start:n.Info.Segment.Stop]))); m != nil {
					if k := typedKinds[m[1]]; k != 0 && k != BlockSketch && n.Parent() == root && n.Lines().Len() > 0 {
						l := n.Lines()
						inner = append(inner, Span{p.off + l.At(0).Start, p.off + l.At(l.Len()-1).Stop})
					}
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.CodeBlock:
			addLines(n)
			return ast.WalkSkipChildren, nil
		case *ast.HTMLBlock:
			addLines(n)
			if n.HasClosure() {
				add(n.ClosureLine.Start, n.ClosureLine.Stop)
			}
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					add(t.Segment.Start, t.Segment.Stop)
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML:
			for i := 0; i < n.Segments.Len(); i++ {
				add(n.Segments.At(i).Start, n.Segments.At(i).Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	return excl, inner
}

func overlaps(spans []Span, s, e int) bool {
	for _, x := range spans {
		if s < x.End && x.Start < e {
			return true
		}
	}
	return false
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// headingLevel 返回文档级 ATX 标题的级别, 其他节点 (含 Setext 标题) 返回 0.
func (p *parser) headingLevel(n node) int {
	if _, ok := n.n.(*ast.Heading); !ok {
		return 0
	}
	line, _ := nextLine(p.d.Raw, n.start)
	m := atxRe.FindSubmatch(line)
	if m == nil {
		return 0
	}
	return len(m[1])
}

// heading 返回标题去掉锚点后的文字与锚点 ID.
func (p *parser) heading(n ast.Node) (title, id string) {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		seg := n.Lines().At(i)
		b.Write(seg.Value(p.src))
	}
	return splitAnchor(strings.TrimSpace(b.String()))
}

// splitAnchor 从标题文字中分离末尾的 {#id}.
func splitAnchor(s string) (title, id string) {
	if m := anchorRe.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1]), m[2]
	}
	return s, ""
}

// claim 在文件级命名空间登记 ID, 重复时记一条诊断.
func (p *parser) claim(id string, line int) {
	if first, ok := p.ids[id]; ok {
		p.diag(SeverityError, line, "duplicate-id",
			fmt.Sprintf("ID「%s」在文件内重复，首次出现于第 %d 行", id, first),
			"区块锚点与带类型的块的 #id 共享文件级命名空间，为其中一处改用唯一 ID")
		return
	}
	p.ids[id] = line
}

func (p *parser) diag(sev Severity, line int, code, msg, fix string) {
	p.d.Diags = append(p.d.Diags, Diagnostic{Severity: sev, Line: line, Code: code, Message: msg, Fix: fix})
}

func (p *parser) lineNo(off int) int {
	return sort.Search(len(p.lineStarts), func(i int) bool { return p.lineStarts[i] > off })
}

func (p *parser) lineStart(off int) int {
	return p.lineStarts[p.lineNo(off)-1]
}

func (p *parser) lineEnd(off int) int {
	_, next := nextLine(p.d.Raw, off)
	return next
}

// trimBlank 去掉区间首尾的空白行, 结果的终点落在最后一个非空行的换行之后.
func (p *parser) trimBlank(s Span) Span {
	raw := p.d.Raw
	for s.Start < s.End {
		line, next := nextLine(raw[:s.End], s.Start)
		if len(bytes.TrimSpace(line)) > 0 {
			break
		}
		s.Start = next
	}
	for s.End > s.Start {
		ls := s.Start + bytes.LastIndexByte(raw[s.Start:s.End-1], '\n') + 1
		if len(bytes.TrimSpace(raw[ls:s.End])) > 0 {
			break
		}
		s.End = ls
	}
	return s
}
