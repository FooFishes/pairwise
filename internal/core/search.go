package core

import (
	"context"
	"regexp"
	"strings"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
)

// maxHits 是一次搜索最多返回的区块数.
const maxHits = 50

var (
	// 规则与表格行开头的编号 (3).
	lineNumRe = regexp.MustCompile(`^(\|\s*)?\(\d+\)\s*`)
	// 开发者在工作台中看不到的标记: 可改的值的花括号、代码与加粗.
	markup = strings.NewReplacer("{", "", "}", "", "`", "", "**", "")
)

// plain 把一行原文写成工作台中显示的文字.
func plain(line string) string {
	return strings.TrimSpace(markup.Replace(lineNumRe.ReplaceAllString(strings.TrimSpace(line), "$1")))
}

// Search 在前言区与各区块中查找全部关键词都出现的一行; 每个区块只给出第一处, 标题匹配时不再查正文.
func (w *Workspace) Search(ctx context.Context, req *pairv1.SearchRequest) (*pairv1.SearchResponse, error) {
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	resp := &pairv1.SearchResponse{}
	terms := strings.Fields(strings.ToLower(plain(req.Query)))
	if len(terms) == 0 {
		return resp, nil
	}
	match := func(s string) bool {
		s = strings.ToLower(s)
		for _, t := range terms {
			if !strings.Contains(s, t) {
				return false
			}
		}
		return true
	}
	find := func(raw string) string {
		for line := range strings.Lines(raw) {
			// 围栏行只有块的种类与标题的写法, 不是正文.
			if text := plain(line); !strings.HasPrefix(strings.TrimSpace(line), "```") && match(text) {
				return text
			}
		}
		return ""
	}
	for _, e := range ix.Entries {
		if e.Doc == nil {
			continue
		}
		hit := func(s *doc.Section, text string) {
			h := &pairv1.SearchHit{DocId: e.ID, Kind: pairv1.DocKind(e.Kind), DocTitle: e.Doc.Title, Text: text}
			if s != nil {
				h.SectionId, h.SectionTitle = s.ID, s.Title
			}
			resp.Hits = append(resp.Hits, h)
		}
		for _, b := range e.Doc.PreambleBlocks {
			// 文档标题由 ⌘K 的文档列表匹配.
			if text := find(string(e.Doc.Raw[b.Span.Start:b.Span.End])); text != "" && !strings.HasPrefix(text, "# ") {
				hit(nil, strings.TrimPrefix(text, "- "))
				break
			}
		}
		for _, s := range e.Doc.Sections {
			if match(plain(s.Title)) {
				hit(s, "")
			} else if text := findPoint(s.Points, find); text != "" {
				hit(s, text)
			}
			if len(resp.Hits) >= maxHits {
				return resp, nil
			}
		}
	}
	return resp, nil
}

// findPoint 按显示顺序在条目树中查找.
func findPoint(ps []*doc.Point, find func(string) string) string {
	for _, p := range ps {
		text := p.Text
		if p.Part == doc.PartHeading {
			text = p.Block.Title
		}
		if s := find(text); s != "" {
			return s
		}
		if s := findPoint(p.Children, find); s != "" {
			return s
		}
	}
	return ""
}
