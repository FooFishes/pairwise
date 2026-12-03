package doc

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// tableRuleRe 匹配 GFM 表格第二行的分隔线.
var tableRuleRe = regexp.MustCompile(`^[ \t|:-]*-[ \t|:-]*$`)

// Point 是区块正文大纲中的一个条目: 上层条目是要点, Children 是挂在它下面的细则.
type Point struct {
	// Span 覆盖条目所占的整行 (含下级条目), 不含首尾空行.
	Span Span
	// Head 是条目自身所占的行, 不含下级条目; 列表项没有首段时为空区间.
	Head Span
	// Indent 是条目内容所在的列: 下级条目的原文去掉这么多列的缩进, 列表项的首行去掉的是列表标记.
	Indent int
	// Marker 是列表项的标记: 无序为 •, 有序为 1. 形式, 非列表项为空.
	Marker string
	// Hash 是去掉缩进与列表标记后条目原文 (含下级条目) 的哈希, HeadHash 只含条目自身.
	Hash, HeadHash string
	// Text 是去掉缩进与列表标记后条目自身的原文.
	Text string
	// Block 是条目自身的内容块; Markdown 类的原文见 Text.
	Block Block
	// Codes 是条目自身文字中各行内代码内容的区间, 按出现顺序排列.
	Codes    []Span
	Children []*Point
	Line     int
	// item 标记列表项: 去缩进时首行按列数截掉标记.
	item bool
}

// unit 是同一层级中的一个待归组的块: AST 节点, 或顶层的容器块.
type unit struct {
	node
	block *Block
}

// points 把区块正文的文档级节点切成条目树; blocks 是同一范围已切好的预设组件, 容器整体作为一个条目.
func (p *parser) points(nodes []node, blocks []Block) []*Point {
	var us []unit
	for _, n := range nodes {
		if i := slices.IndexFunc(blocks, func(b Block) bool {
			return b.Kind >= BlockCompare && b.Span.Start <= n.start && n.start < b.Span.End
		}); i >= 0 {
			if b := &blocks[i]; n.start == b.Span.Start {
				us = append(us, unit{node: node{start: b.Span.Start, end: b.Span.End}, block: b})
			}
			continue
		}
		if _, ok := n.n.(*ast.HTMLBlock); ok {
			continue
		}
		us = append(us, unit{node: n})
	}
	return p.group(us, 0)
}

// group 把同一层级的块归组为条目, indent 是这一层内容所在的列.
func (p *parser) group(us []unit, indent int) []*Point {
	var out []*Point
	for i := 0; i < len(us); i++ {
		u := us[i]
		until := func(stop func(unit) bool) int {
			j := i + 1
			for j < len(us) && !stop(us[j]) {
				j++
			}
			return j
		}
		j := i + 1
		switch lv := headingOf(u); {
		case u.block != nil:
		case lv > 0:
			j = until(func(x unit) bool { l := headingOf(x); return l > 0 && l <= lv })
		case isStrongLead(u):
			j = until(func(x unit) bool { return headingOf(x) > 0 || isStrongLead(x) })
		case p.isColonLead(u) && j < len(us) && p.isBody(us[j]):
			j++
		default:
			if l, ok := u.n.(*ast.List); ok {
				for k, it := range p.children(l, u.end) {
					out = append(out, p.item(l, it, k))
				}
				continue
			}
		}
		pt := p.leaf(u, indent)
		if j > i+1 {
			pt.Children = p.group(us[i+1:j], indent)
			if n := len(pt.Children); n > 0 {
				pt.Span.End = pt.Children[n-1].Span.End
				pt.Hash = Hash(dedent(p.d.Text(pt.Span), indent, false))
			}
			i = j - 1
		}
		out = append(out, pt)
	}
	return out
}

// leaf 构造没有下级的条目.
func (p *parser) leaf(u unit, indent int) *Point {
	span := p.trimBlank(Span{u.start, u.end})
	pt := &Point{Span: span, Head: span, Indent: indent, Line: p.lineNo(span.Start)}
	switch {
	case u.block != nil:
		pt.Block = *u.block
	default:
		if b, ok := p.code(u.node); ok {
			pt.Block = b
		} else {
			pt.Block = Block{Kind: BlockMarkdown, Span: span, Line: pt.Line}
			pt.Codes = p.codes(u.n)
		}
	}
	text := dedent(p.d.Text(span), indent, false)
	pt.Text = string(text)
	pt.Hash = Hash(text)
	pt.HeadHash = pt.Hash
	return pt
}

// item 构造列表项条目: 首段为条目自身, 其余内容为下级条目.
func (p *parser) item(l *ast.List, it node, k int) *Point {
	li, _ := it.n.(*ast.ListItem)
	col := p.off + it.n.Pos() - it.start
	if li != nil {
		col += li.Offset
	}
	span := p.trimBlank(Span{it.start, it.end})
	pt := &Point{Span: span, Head: Span{span.Start, span.Start}, Indent: col, Marker: "•", Line: p.lineNo(span.Start), item: true}
	if l.IsOrdered() {
		pt.Marker = fmt.Sprintf("%d.", l.Start+k)
	}
	kids := p.children(it.n, it.end)
	if len(kids) > 0 {
		switch kids[0].n.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			pt.Head = p.trimBlank(Span{it.start, kids[0].end})
			pt.Codes = p.codes(kids[0].n)
			kids = kids[1:]
		}
	}
	pt.Block = Block{Kind: BlockMarkdown, Span: pt.Head, Line: pt.Line}
	var us []unit
	for _, c := range kids {
		if _, ok := c.n.(*ast.HTMLBlock); !ok {
			us = append(us, unit{node: c})
		}
	}
	pt.Children = p.group(us, col)
	head := dedent(p.d.Text(pt.Head), col, true)
	pt.Text = string(head)
	pt.HeadHash = Hash(head)
	pt.Hash = Hash(dedent(p.d.Text(span), col, true))
	return pt
}

// children 返回块级节点的子节点及其行区间, 最后一个子节点延伸到 end.
func (p *parser) children(parent ast.Node, end int) []node {
	var out []node
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		start := end
		if pos := c.Pos(); pos >= 0 {
			start = p.lineStart(p.off + pos)
		}
		out = append(out, node{n: c, start: start})
	}
	for i := range out {
		out[i].end = end
		if i+1 < len(out) {
			out[i].end = out[i+1].start
		}
	}
	return out
}

// codes 返回段落或标题中各行内代码内容的区间.
func (p *parser) codes(n ast.Node) []Span {
	var out []Span
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		cs, ok := c.(*ast.CodeSpan)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		first, _ := cs.FirstChild().(*ast.Text)
		last, _ := cs.LastChild().(*ast.Text)
		if first != nil && last != nil {
			out = append(out, Span{p.off + first.Segment.Start, p.off + last.Segment.Stop})
		}
		return ast.WalkSkipChildren, nil
	})
	return out
}

func headingOf(u unit) int {
	if h, ok := u.n.(*ast.Heading); ok {
		return h.Level
	}
	return 0
}

// isStrongLead 报告是否为独占一段的加粗文字.
func isStrongLead(u unit) bool {
	if _, ok := u.n.(*ast.Paragraph); !ok || u.n.ChildCount() != 1 {
		return false
	}
	e, ok := u.n.FirstChild().(*ast.Emphasis)
	return ok && e.Level == 2
}

// isColonLead 报告是否为以冒号结尾的段落.
func (p *parser) isColonLead(u unit) bool {
	if _, ok := u.n.(*ast.Paragraph); !ok {
		return false
	}
	t := strings.TrimSpace(string(p.d.Raw[u.start:u.end]))
	return strings.HasSuffix(t, "：") || strings.HasSuffix(t, ":")
}

// isBody 报告一个块能否作为冒号段落引出的内容: 列表、代码块、表格或预设组件.
func (p *parser) isBody(u unit) bool {
	if u.block != nil {
		return true
	}
	switch u.n.(type) {
	case *ast.List, *ast.FencedCodeBlock, *ast.CodeBlock:
		return true
	case *ast.Paragraph:
		lines := bytes.SplitN(bytes.TrimSpace(p.d.Raw[u.start:u.end]), []byte("\n"), 3)
		return len(lines) >= 2 && bytes.Contains(lines[0], []byte("|")) && tableRuleRe.Match(bytes.TrimRight(lines[1], "\r"))
	}
	return false
}

// dedent 去掉每行至多 n 列的行首空格; item 为真时首行直接截掉前 n 个字节 (缩进与列表标记).
func dedent(b []byte, n int, item bool) []byte {
	if n == 0 {
		return b
	}
	lines := bytes.SplitAfter(b, []byte("\n"))
	for i, l := range lines {
		k := 0
		if i == 0 && item {
			k = min(n, len(bytes.TrimRight(l, "\r\n")))
		} else {
			for k < n && k < len(l) && l[k] == ' ' {
				k++
			}
		}
		lines[i] = l[k:]
	}
	return bytes.Join(lines, nil)
}

// Covered 返回去掉待核对条目后的区块原文, 即 confirmed_hash 覆盖的内容. 条目所占的行整体去掉,
// 条目前一行为空行 (或条目位于区块开头) 时连同其后紧邻的空行一起去掉, 使结果与条目加入之前一致.
func (d *Document) Covered(s *Section, pending []string) []byte {
	var cut []Span
	var walk func(ps []*Point)
	walk = func(ps []*Point) {
		for _, p := range ps {
			if slices.Contains(pending, p.Hash) {
				cut = append(cut, d.lines(p.Span, s.Span))
			} else {
				walk(p.Children)
			}
		}
	}
	walk(s.Points)
	if len(cut) == 0 {
		return d.Text(s.Span)
	}
	var out []byte
	at := s.Span.Start
	for _, c := range cut {
		out = append(out, d.Raw[at:c.Start]...)
		at = c.End
	}
	return append(out, d.Raw[at:s.Span.End]...)
}

// lines 把条目区间扩展为删除它时应去掉的行: 前一行为空行或条目位于 within 开头时, 包含其后紧邻的空行.
func (d *Document) lines(p, within Span) Span {
	if p.Start > within.Start {
		prev := bytes.LastIndexByte(d.Raw[within.Start:p.Start-1], '\n') + 1 + within.Start
		if len(bytes.TrimSpace(d.Raw[prev:p.Start])) > 0 {
			return p
		}
	}
	for p.End < within.End {
		line, next := nextLine(d.Raw[:within.End], p.End)
		if len(bytes.TrimSpace(line)) > 0 {
			break
		}
		p.End = next
	}
	return p
}

// HashWith 返回以 pending 为待核对条目时的区块哈希.
func (d *Document) HashWith(s *Section, pending []string) string {
	return Hash(d.Covered(s, pending))
}

// Pending 返回区块中最外层的待核对条目.
func (d *Document) Pending(s *Section) []*Point {
	m := d.Meta(s.ID)
	if m == nil || len(m.Pending) == 0 {
		return nil
	}
	var out []*Point
	var walk func(ps []*Point)
	walk = func(ps []*Point) {
		for _, p := range ps {
			if slices.Contains(m.Pending, p.Hash) {
				out = append(out, p)
			} else {
				walk(p.Children)
			}
		}
	}
	walk(s.Points)
	return out
}

// Path 返回哈希为 hash 的首个条目在条目树中的下标路径, 不存在时返回 nil.
func (s *Section) Path(hash string) []int {
	var find func(ps []*Point, path []int) []int
	find = func(ps []*Point, path []int) []int {
		for i, p := range ps {
			here := append(slices.Clone(path), i)
			if p.Hash == hash {
				return here
			}
			if r := find(p.Children, here); r != nil {
				return r
			}
		}
		return nil
	}
	return find(s.Points, nil)
}

// At 返回下标路径上的各级条目 (从最外层到目标), 路径无效时返回 nil.
func (s *Section) At(path []int) []*Point {
	var out []*Point
	ps := s.Points
	for _, i := range path {
		if i < 0 || i >= len(ps) {
			return nil
		}
		out = append(out, ps[i])
		ps = ps[i].Children
	}
	return out
}

// MarkPending 对比新旧两版区块的条目树, 返回新版中应记为待核对的条目哈希: 原先待核对且仍存在的条目,
// 以及新增或自身文字被改动的条目. 自身文字未变、只是下级有变化的条目逐级向下对比; 与之对应的原条目本身
// 待核对时整条继续待核对, 不让未核对的内容因再次改动而计入区块哈希.
func MarkPending(cur, old *Section, oldPending []string) []string {
	// safe 是旧版中既不待核对、也不在待核对条目内部的条目, 按哈希索引.
	safe := map[string]*Point{}
	var collect func(ps []*Point)
	collect = func(ps []*Point) {
		for _, p := range ps {
			if !slices.Contains(oldPending, p.Hash) {
				safe[p.Hash] = p
				collect(p.Children)
			}
		}
	}
	collect(old.Points)
	var out []string
	add := func(h string) {
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	var mark func(ns, os []*Point)
	mark = func(ns, os []*Point) {
		for _, n := range ns {
			if slices.Contains(oldPending, n.Hash) {
				add(n.Hash)
				continue
			}
			// 内容未变的条目沿用原状态, 其下原先待核对的条目继续待核对.
			if o := safe[n.Hash]; o != nil {
				mark(n.Children, o.Children)
				continue
			}
			i := slices.IndexFunc(os, func(o *Point) bool { return o.HeadHash == n.HeadHash })
			switch {
			case i < 0 || slices.Contains(oldPending, os[i].Hash):
				add(n.Hash)
			case len(n.Children) > 0:
				mark(n.Children, os[i].Children)
			}
		}
	}
	mark(cur.Points, old.Points)
	return out
}

// SetCode 把条目自身文字中第 index 个行内代码的内容由 old 改为 value, 返回改写后的整份文档.
func (d *Document) SetCode(p *Point, index int, old, value string) ([]byte, error) {
	if index < 0 || index >= len(p.Codes) {
		return nil, fmt.Errorf("条目中没有第 %d 个可改的值", index+1)
	}
	c := p.Codes[index]
	if got := string(d.Raw[c.Start:c.End]); got != old {
		return nil, fmt.Errorf("该值已变为「%s」", got)
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "`\r\n") {
		return nil, fmt.Errorf("新值不能为空，也不能包含换行或反引号")
	}
	return slices.Concat(d.Raw[:c.Start], []byte(value), d.Raw[c.End:]), nil
}

// Remove 返回从区块中删除条目所占各行后的整份文档.
func (d *Document) Remove(s *Section, p *Point) []byte {
	c := d.lines(p.Span, s.Span)
	return slices.Concat(d.Raw[:c.Start], d.Raw[c.End:])
}
