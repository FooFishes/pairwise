package doc

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// tableRuleRe 匹配 GFM 表格第二行的分隔线.
var tableRuleRe = regexp.MustCompile(`^[ \t|:-]*-[ \t|:-]*$`)

// numRe 匹配规则开头的编号 (3), tableNumRe 匹配表格行第一个单元格开头的编号.
var (
	numRe      = regexp.MustCompile(`^\((\d+)\) `)
	tableNumRe = regexp.MustCompile(`^[ \t]*\|?[ \t]*\((\d+)\) `)
	valueRe    = regexp.MustCompile(`\{([^{}\n]*)\}`)
)

// Part 是条目在单元中所属的部分.
type Part int

const (
	PartIntro Part = iota + 1
	PartView
	PartRule
	PartException
	// PartHeading 是 ### 小节的标题, 小节的条目是它的下级.
	PartHeading
)

// Point 是区块正文中的一个条目: 说明、视图、规则或例外; 小节标题与表格以下级条目容纳小节内容与表格行.
type Point struct {
	// Span 覆盖条目所占的整行 (含下级条目), 不含首尾空行.
	Span Span
	// Head 是条目自身所占的行, 不含下级条目; 列表项没有首段时为空区间.
	Head Span
	// Indent 是条目内容所在的列: 下级条目的原文去掉这么多列的缩进, 列表项的首行去掉的是列表标记.
	Indent int
	// Marker 是列表项的标记: 无序为 •, 有序为 1. 或 1) 形式, 非列表项为空.
	Marker string
	// Hash 是去掉缩进与列表标记后条目原文 (含下级条目) 的哈希, HeadHash 只含条目自身.
	Hash, HeadHash string
	// Text 是去掉缩进与列表标记后条目自身的原文.
	Text string
	// Block 是条目自身的内容块; Markdown 类的原文见 Text. 小节标题的 Block.Title 是去掉锚点的标题.
	Block Block
	// Values 是条目自身文字中各个可改的值 {…} 花括号之内的区间, 按出现顺序排列.
	Values []Span
	// Part 只在单元的顶层条目上设置.
	Part Part
	// Num 是规则或表格行开头的编号 (3), 没有时为 0.
	Num      int
	Children []*Point
	Line     int
	// Row 标记表格行.
	Row bool
}

// Unit 是说明、视图、规则、例外四部分所在的单位: 没有 ### 小节的区块整体是一个单元, 有小节时每个小节是一个单元,
// 第一个 ### 之前的内容另成一个没有 ID 的单元.
type Unit struct {
	// ID 与 Title 是小节的锚点与标题, 区块自身的单元为空.
	ID, Title string
	// Sub 标记 ### 小节.
	Sub  bool
	Line int
	// Points 是单元的顶层条目; 小节的条目是小节标题的下级.
	Points []*Point
}

// Sketch 返回单元中的草图引用, 没有时返回 nil.
func (u *Unit) Sketch() *Block {
	for _, p := range u.Points {
		if p.Block.Kind == BlockSketch {
			return &p.Block
		}
	}
	return nil
}

// unit 是同一层级中的一个待归组的块: AST 节点, 或顶层的带类型的块.
type unit struct {
	node
	block *Block
	// exc 标记独占一段的「例外：」, 它不是条目, 其后的条目属于例外.
	exc bool
}

// points 把区块正文的文档级节点切成条目树与单元; blocks 是同一范围已切好的组件, 带类型的块整体作为一个条目.
func (p *parser) points(nodes []node, blocks []Block) ([]*Point, []*Unit) {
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
		u := unit{node: n}
		if _, ok := n.n.(*ast.Paragraph); ok {
			t := strings.TrimSpace(string(p.d.Raw[n.start:n.end]))
			u.exc = t == "例外：" || t == "例外:"
		}
		us = append(us, u)
	}
	var heads []int
	for i, u := range us {
		if u.block == nil && headingOf(u) == 3 {
			heads = append(heads, i)
		}
	}
	end := len(us)
	if len(heads) > 0 {
		end = heads[0]
	}
	var out []*Point
	var units []*Unit
	if end > 0 || len(heads) == 0 {
		lead := &Unit{Points: p.classify(us[:end])}
		if len(lead.Points) > 0 {
			lead.Line = lead.Points[0].Line
		}
		units = append(units, lead)
		out = append(out, lead.Points...)
	}
	for k, hi := range heads {
		next := len(us)
		if k+1 < len(heads) {
			next = heads[k+1]
		}
		h := p.leaf(us[hi], 0)
		h.Part = PartHeading
		var id string
		h.Block.Title, id = p.heading(us[hi].n)
		h.Values = nil
		h.Children = p.classify(us[hi+1 : next])
		if n := len(h.Children); n > 0 {
			h.Span.End = h.Children[n-1].Span.End
			h.Hash = Hash(p.d.Text(h.Span))
		}
		units = append(units, &Unit{ID: id, Title: h.Block.Title, Sub: true, Line: h.Line, Points: h.Children})
		out = append(out, h)
	}
	return out, units
}

// classify 把一个单元的块切成条目, 并按出现顺序标出说明、视图、规则与例外.
func (p *parser) classify(us []unit) []*Point {
	const (
		intro = iota
		rules
		exceptions
	)
	state := intro
	var out []*Point
	for _, u := range us {
		if u.exc {
			state = exceptions
			continue
		}
		part := PartRule
		switch {
		case state == exceptions:
			part = PartException
		case state == intro && p.isPara(u):
			part = PartIntro
		case state == intro:
			state = rules
			if p.isView(u) {
				part = PartView
			}
		}
		for _, pt := range p.group([]unit{u}, 0) {
			pt.Part = part
			out = append(out, pt)
		}
	}
	return out
}

// isPara 报告块是否为普通段落 (不是表格).
func (p *parser) isPara(u unit) bool {
	_, ok := u.n.(*ast.Paragraph)
	return ok && u.block == nil && !p.isTable(u)
}

// isView 报告块能否作为视图: 草图引用、方案对比、场景、表格、有序列表与 mermaid 时序图.
func (p *parser) isView(u unit) bool {
	if u.block != nil {
		return u.block.Kind != BlockWorkaround
	}
	if l, ok := u.n.(*ast.List); ok {
		return l.IsOrdered()
	}
	if _, ok := p.code(u.node); ok {
		return true
	}
	return p.isTable(u)
}

// group 把同一层级的块切成条目, indent 是这一层内容所在的列.
func (p *parser) group(us []unit, indent int) []*Point {
	var out []*Point
	for _, u := range us {
		if l, ok := u.n.(*ast.List); ok && u.block == nil {
			for k, it := range p.children(l, u.end) {
				out = append(out, p.item(l, it, k))
			}
			continue
		}
		out = append(out, p.leaf(u, indent))
	}
	return out
}

// leaf 构造没有下级的条目; 表格的每一行是它的下级条目.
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
			pt.Values = p.values(u.n, span)
		}
	}
	text := dedent(p.d.Text(span), indent, false)
	pt.Text = string(text)
	pt.Hash = Hash(text)
	pt.HeadHash = pt.Hash
	if u.block == nil && p.isTable(u) {
		p.rows(pt)
	}
	return pt
}

// rows 把表格条目自身收窄到表头与分隔线, 其后每一行成为一个下级条目.
func (p *parser) rows(pt *Point) {
	raw := p.d.Raw
	_, at := nextLine(raw[:pt.Span.End], pt.Span.Start)
	_, at = nextLine(raw[:pt.Span.End], at)
	pt.Head = Span{pt.Span.Start, at}
	values := pt.Values
	pt.Values = nil
	for at < pt.Span.End {
		_, next := nextLine(raw[:pt.Span.End], at)
		row := &Point{Span: Span{at, next}, Head: Span{at, next}, Indent: pt.Indent, Line: p.lineNo(at), Row: true}
		row.Block = Block{Kind: BlockMarkdown, Span: row.Span, Line: row.Line}
		text := dedent(raw[at:next], pt.Indent, false)
		row.Text = string(text)
		row.Hash = Hash(text)
		row.HeadHash = row.Hash
		for _, v := range values {
			if at <= v.Start && v.End <= next {
				row.Values = append(row.Values, v)
			}
		}
		if m := tableNumRe.FindStringSubmatch(row.Text); m != nil {
			row.Num, _ = strconv.Atoi(m[1])
		}
		pt.Children = append(pt.Children, row)
		at = next
	}
	head := dedent(raw[pt.Head.Start:pt.Head.End], pt.Indent, false)
	pt.Text = string(head)
	pt.HeadHash = Hash(head)
}

// item 构造列表项条目: 首段为条目自身, 其余内容为下级条目.
func (p *parser) item(l *ast.List, it node, k int) *Point {
	li, _ := it.n.(*ast.ListItem)
	col := p.off + it.n.Pos() - it.start
	if li != nil {
		col += li.Offset
	}
	span := p.trimBlank(Span{it.start, it.end})
	pt := &Point{Span: span, Head: Span{span.Start, span.Start}, Indent: col, Marker: "•", Line: p.lineNo(span.Start)}
	if l.IsOrdered() {
		pt.Marker = fmt.Sprintf("%d%c", l.Start+k, l.Marker)
	}
	kids := p.children(it.n, it.end)
	if len(kids) > 0 {
		switch kids[0].n.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			pt.Head = p.trimBlank(Span{it.start, kids[0].end})
			pt.Values = p.values(kids[0].n, pt.Head)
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
	if m := numRe.FindStringSubmatch(pt.Text); m != nil {
		pt.Num, _ = strconv.Atoi(m[1])
	}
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

// values 返回 span 中各个可改的值 {…} 花括号之内的区间. 行内代码与 HTML 中的花括号、\{ 转义、
// 以 # 开头或含 = 的花括号 (属性) 不算.
func (p *parser) values(n ast.Node, span Span) []Span {
	var excl []Span
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.CodeSpan:
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if t, ok := t.(*ast.Text); ok {
					excl = append(excl, Span{p.off + t.Segment.Start, p.off + t.Segment.Stop})
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML:
			for i := 0; i < c.Segments.Len(); i++ {
				excl = append(excl, Span{p.off + c.Segments.At(i).Start, p.off + c.Segments.At(i).Stop})
			}
		}
		return ast.WalkContinue, nil
	})
	return valueSpans(p.d.Raw, span, excl)
}

// valueSpans 在 raw 的 span 区间中查找可改的值, 跳过 excl 覆盖的位置.
func valueSpans(raw []byte, span Span, excl []Span) []Span {
	var out []Span
	for _, m := range valueRe.FindAllSubmatchIndex(raw[span.Start:span.End], -1) {
		s, e := span.Start+m[2], span.Start+m[3]
		inner := strings.TrimSpace(string(raw[s:e]))
		if inner == "" || strings.HasPrefix(inner, "#") || strings.Contains(inner, "=") ||
			s-2 >= 0 && raw[s-2] == '\\' || overlaps(excl, s-1, e+1) {
			continue
		}
		out = append(out, Span{s, e})
	}
	return out
}

// isTable 报告块是否为 GFM 表格: 第一行含竖线, 第二行是分隔线.
func (p *parser) isTable(u unit) bool {
	if _, ok := u.n.(*ast.Paragraph); !ok || u.block != nil {
		return false
	}
	lines := bytes.SplitN(bytes.TrimSpace(p.d.Raw[u.start:u.end]), []byte("\n"), 3)
	return len(lines) >= 2 && bytes.Contains(lines[0], []byte("|")) && tableRuleRe.Match(bytes.TrimRight(lines[1], "\r"))
}

func headingOf(u unit) int {
	if h, ok := u.n.(*ast.Heading); ok {
		return h.Level
	}
	return 0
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

// SetValue 把条目自身文字中第 index 个可改的值由 old 改为 value, 返回改写后的整份文档.
func (d *Document) SetValue(p *Point, index int, old, value string) ([]byte, error) {
	if index < 0 || index >= len(p.Values) {
		return nil, fmt.Errorf("条目中没有第 %d 个可改的值", index+1)
	}
	c := p.Values[index]
	if got := string(d.Raw[c.Start:c.End]); got != old {
		return nil, fmt.Errorf("该值已变为「%s」", got)
	}
	if v := strings.TrimSpace(value); v == "" || strings.ContainsAny(value, "{}\\\r\n") || strings.HasPrefix(v, "#") || strings.Contains(v, "=") {
		return nil, fmt.Errorf("新值不能为空，不能包含换行、花括号或反斜杠，也不能以 # 开头或包含 =")
	}
	return slices.Concat(d.Raw[:c.Start], []byte(value), d.Raw[c.End:]), nil
}

// Remove 返回从区块中删除条目所占各行后的整份文档.
func (d *Document) Remove(s *Section, p *Point) []byte {
	c := d.lines(p.Span, s.Span)
	return slices.Concat(d.Raw[:c.Start], d.Raw[c.End:])
}

// prefix 返回条目首行被 dedent 去掉的字节数: 列表项是缩进与列表标记, 其余是至多 Indent 列的行首空格.
func (d *Document) prefix(p *Point, at int) int {
	line, _ := nextLine(d.Raw, at)
	if p.Marker != "" {
		return min(p.Indent, len(bytes.TrimRight(line, "\r\n")))
	}
	k := 0
	for k < p.Indent && k < len(line) && line[k] == ' ' {
		k++
	}
	return k
}

// SetText 把条目自身的文字改为 text, 返回改写后的整份文档. 首行沿用原有的缩进与列表标记, 其余各行按条目内容所在的列缩进.
// 条目自身是一段文字, 新文字不能含空行.
func (d *Document) SetText(p *Point, text string) ([]byte, error) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("新文字不能为空")
	}
	if p.Head.Start == p.Head.End {
		return nil, fmt.Errorf("条目没有自身的文字")
	}
	lines := strings.Split(text, "\n")
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			return nil, fmt.Errorf("新文字不能含空行")
		}
	}
	head := d.Raw[p.Head.Start:p.Head.End]
	var b bytes.Buffer
	b.Write(head[:d.prefix(p, p.Head.Start)])
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
			b.WriteString(strings.Repeat(" ", p.Indent))
		}
		b.WriteString(strings.TrimLeft(l, " \t"))
	}
	if bytes.HasSuffix(head, []byte("\n")) {
		b.WriteByte('\n')
	}
	return slices.Concat(d.Raw[:p.Head.Start], b.Bytes(), d.Raw[p.Head.End:]), nil
}

// Movable 返回条目可以移动的范围: 同一层中与它相邻的同类条目 (列表项或表格行) 的下标区间 [from, to].
// siblings 是条目所在的一层, i 是条目的下标. 条目不能移动时 from == to.
func Movable(siblings []*Point, i int) (from, to int) {
	kind := func(p *Point) int {
		switch {
		case p.Row:
			return 1
		case p.Marker != "":
			return 2
		}
		return 0
	}
	k := kind(siblings[i])
	if k == 0 {
		return i, i
	}
	from, to = i, i
	for from > 0 && kind(siblings[from-1]) == k {
		from--
	}
	for to < len(siblings)-1 && kind(siblings[to+1]) == k {
		to++
	}
	return from, to
}

// Move 把 siblings 中下标为 i 的条目移到下标 to, 返回改写后的整份文档. 各位置的缩进与列表标记留在原处 (有序列表的序号不变),
// 条目的内容连同下级条目移动; 条目之间的空行也留在原处.
func (d *Document) Move(siblings []*Point, i, to int) ([]byte, error) {
	from, last := Movable(siblings, i)
	if to < from || to > last || from == last {
		return nil, fmt.Errorf("条目只能在同一列表或同一表格中移动")
	}
	if to == i {
		return slices.Clone(d.Raw), nil
	}
	run := siblings[from : last+1]
	type part struct {
		prefix, body []byte
		indent       int
	}
	parts := make([]part, len(run))
	for k, p := range run {
		n := d.prefix(p, p.Span.Start)
		parts[k] = part{d.Raw[p.Span.Start : p.Span.Start+n], d.Raw[p.Span.Start+n : p.Span.End], p.Indent}
	}
	order := make([]int, len(run))
	for k := range order {
		order[k] = k
	}
	order = slices.Insert(slices.Delete(order, i-from, i-from+1), to-from, i-from)
	endNL := bytes.HasSuffix(parts[len(run)-1].body, []byte("\n"))
	var b bytes.Buffer
	for k, src := range order {
		body := bytes.TrimSuffix(parts[src].body, []byte("\n"))
		b.Write(parts[k].prefix)
		b.Write(reindent(body, parts[src].indent, parts[k].indent))
		if k < len(run)-1 || endNL {
			b.WriteByte('\n')
		}
		if k < len(run)-1 {
			b.Write(d.Raw[run[k].Span.End:run[k+1].Span.Start])
		}
	}
	return slices.Concat(d.Raw[:run[0].Span.Start], b.Bytes(), d.Raw[run[len(run)-1].Span.End:]), nil
}

// reindent 把首行之后各行的缩进由 from 列改为 to 列; 空行不变.
func reindent(body []byte, from, to int) []byte {
	if from == to {
		return body
	}
	lines := bytes.Split(body, []byte("\n"))
	for k := 1; k < len(lines); k++ {
		l := lines[k]
		if len(bytes.TrimSpace(l)) == 0 {
			continue
		}
		n := 0
		for n < from && n < len(l) && l[n] == ' ' {
			n++
		}
		lines[k] = slices.Concat(bytes.Repeat([]byte(" "), to), l[n:])
	}
	return bytes.Join(lines, []byte("\n"))
}

// Shape 返回条目树的形状: 各层条目的数目、是否列表项与是否表格行. 就地编辑前后的形状必须一致, 否则说明编辑改变了区块的结构.
func Shape(ps []*Point) string {
	var b strings.Builder
	var walk func(ps []*Point)
	walk = func(ps []*Point) {
		for _, p := range ps {
			switch {
			case p.Row:
				b.WriteByte('r')
			case p.Marker != "":
				b.WriteByte('l')
			default:
				b.WriteByte('p')
			}
			if len(p.Children) > 0 {
				b.WriteByte('(')
				walk(p.Children)
				b.WriteByte(')')
			}
		}
	}
	walk(ps)
	return b.String()
}
