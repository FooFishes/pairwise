package doc

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// headingAnchorRe 匹配标题行末尾的锚点.
var headingAnchorRe = regexp.MustCompile(`[ \t]*\{#` + idPattern + `\}[ \t]*$`)

// edit 把 Raw 中的 span 替换为 text.
type edit struct {
	span Span
	text []byte
}

// Export 生成适合阅读的 Markdown: 去掉 Frontmatter、锚点、草图引用与规则编号, 可改的值写成普通文字,
// 带类型的块展开为小标题或引用块, 引用 @doc#sec 写成被引用区块的标题. resolve 返回引用目标的说法, 找不到时返回 false.
func (d *Document) Export(resolve func(Target) (string, bool)) []byte {
	p := newParser(d)
	root, _ := p.nodes(len(d.Raw))
	var edits []edit
	drop := func(s Span) { edits = append(edits, edit{span: s}) }

	// 标题的锚点: 区块、小节, 以及其余标题.
	var walk func(p *parser, root ast.Node)
	walk = func(p *parser, root ast.Node) {
		excl, inner := p.scan(root)
		for c := root.FirstChild(); c != nil; c = c.NextSibling() {
			if _, ok := c.(*ast.Heading); ok {
				start := p.lineStart(p.off + c.Lines().At(0).Start)
				line, _ := nextLine(d.Raw, start)
				if loc := headingAnchorRe.FindIndex(bytes.TrimRight(line, "\r\n")); loc != nil {
					drop(Span{start + loc[0], start + loc[1]})
				}
			}
		}
		for _, v := range valueSpans(p.src, Span{0, len(p.src)}, excl) {
			drop(Span{p.off + v.Start - 1, p.off + v.Start})
			drop(Span{p.off + v.End, p.off + v.End + 1})
		}
		for _, s := range inner {
			sp := p.sub(s)
			r, _ := sp.nodes(s.End)
			walk(sp, r)
		}
	}
	walk(p, root)

	for _, r := range d.Refs {
		if text, ok := resolve(r.Target); ok {
			edits = append(edits, edit{span: r.Span, text: []byte(text)})
		}
	}
	// 规则与表格行开头的编号.
	var nums func(ps []*Point)
	nums = func(ps []*Point) {
		for _, pt := range ps {
			if pt.Num > 0 {
				mark := "(" + strconv.Itoa(pt.Num) + ") "
				if i := bytes.Index(d.Raw[pt.Head.Start:pt.Head.End], []byte(mark)); i >= 0 {
					drop(Span{pt.Head.Start + i, pt.Head.Start + i + len(mark)})
				}
			}
			nums(pt.Children)
		}
	}
	// 带类型的块: 草图引用去掉, 其余展开; level 是块所在位置的标题级别.
	typed := func(bs []Block, level func(off int) int) {
		for _, b := range bs {
			switch b.Kind {
			case BlockSketch:
				drop(d.withBlankAfter(b.Span))
			case BlockCompare, BlockScenarios, BlockWorkaround:
				edits = append(edits, edit{span: b.Span, text: d.expand(b, level(b.Span.Start), &edits)})
			}
		}
	}
	typed(d.PreambleBlocks, func(int) int { return 1 })
	for _, s := range d.Sections {
		nums(s.Points)
		var subs []int
		for _, pt := range s.Points {
			if pt.Part == PartHeading {
				subs = append(subs, pt.Span.Start)
			}
		}
		typed(s.Blocks, func(off int) int {
			if len(subs) > 0 && subs[0] < off {
				return 3
			}
			return 2
		})
	}
	return bytes.TrimLeft(d.apply(Span{d.FrontEnd, len(d.Raw)}, edits), "\n")
}

// withBlankAfter 把区间延伸到其后紧邻的空行之后.
func (d *Document) withBlankAfter(s Span) Span {
	for s.End < len(d.Raw) {
		line, next := nextLine(d.Raw, s.End)
		if len(bytes.TrimSpace(line)) > 0 {
			break
		}
		s.End = next
	}
	return s
}

// expand 把方案对比、场景与过渡做法展开为普通 Markdown. 块内容中的编辑由 edits 提供.
func (d *Document) expand(b Block, level int, edits *[]edit) []byte {
	var out bytes.Buffer
	if b.Kind == BlockWorkaround {
		head := "过渡做法"
		if b.Condition != "" {
			head += "（解除条件：" + b.Condition + "）"
		}
		out.WriteString("> **" + head + "**\n>\n")
		body := bytes.TrimRight(d.apply(b.Body, *edits), "\n")
		for _, l := range strings.Split(string(body), "\n") {
			out.WriteString(strings.TrimRight("> "+l, " ") + "\n")
		}
		return out.Bytes()
	}
	h := strings.Repeat("#", min(level+1, 6))
	if b.Title != "" {
		out.WriteString(h + " " + b.Title + "\n\n")
		h = strings.Repeat("#", min(level+2, 6))
	}
	lead := b.Body
	if len(b.Items) > 0 {
		lead.End = b.Items[0].Span.Start
	}
	if t := bytes.TrimSpace(d.apply(lead, *edits)); len(t) > 0 {
		out.Write(t)
		out.WriteString("\n\n")
	}
	for _, it := range b.Items {
		out.WriteString(h + " " + it.Title + "\n\n")
		if t := bytes.TrimSpace(d.apply(it.Body, *edits)); len(t) > 0 {
			out.Write(t)
			out.WriteString("\n\n")
		}
	}
	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

// apply 返回 span 中的原文应用 edits 后的结果; 落在 span 之外或与先前编辑重叠的编辑跳过.
func (d *Document) apply(span Span, edits []edit) []byte {
	es := slices.Clone(edits)
	slices.SortStableFunc(es, func(a, b edit) int {
		if a.span.Start != b.span.Start {
			return a.span.Start - b.span.Start
		}
		return b.span.End - a.span.End
	})
	var out []byte
	at := span.Start
	for _, e := range es {
		if e.span.Start < at || e.span.End > span.End {
			continue
		}
		out = append(out, d.Raw[at:e.span.Start]...)
		out = append(out, e.text...)
		at = e.span.End
	}
	return append(out, d.Raw[at:span.End]...)
}
