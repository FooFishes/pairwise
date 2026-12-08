package core

import (
	"context"
	"fmt"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Export 把文档导出为适合阅读的 Markdown, 不读取草图, 不写任何文件.
func (w *Workspace) Export(ctx context.Context, req *pairv1.ExportRequest) (*pairv1.ExportResponse, error) {
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	entries := ix.Entries
	if len(req.Ids) > 0 {
		entries = nil
		for _, id := range req.Ids {
			e, err := findDoc(ix, id)
			if err != nil {
				return nil, err
			}
			entries = append(entries, e)
		}
	}
	resp := &pairv1.ExportResponse{}
	for _, e := range entries {
		if e.Doc == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
				"%s 无法解析：%v，无法导出。\n修复操作：执行 `pair check` 查看问题并修正后重试，或只导出其他文档", e.Rel, e.Err))
		}
		resp.Docs = append(resp.Docs, &pairv1.ExportedDoc{Id: e.ID, Markdown: string(e.Doc.Export(resolver(ix)))})
	}
	return resp, nil
}

// resolver 把引用写成被引用的标题: 区块与小节写「标题」（文档名）, 整篇文档写「文档名」.
func resolver(ix *repo.Index) func(doc.Target) (string, bool) {
	return func(t doc.Target) (string, bool) {
		e := ix.Doc(t.Doc)
		if e == nil || e.Doc == nil {
			return "", false
		}
		name := e.Doc.Title
		if name == "" {
			name = e.ID
		}
		if t.Section == "" {
			return "「" + name + "」", true
		}
		title := ""
		if s := e.Doc.Section(t.Section); s != nil {
			title = s.Title
			if u := s.Sub(t.Item); t.Item != "" {
				if u == nil {
					return "", false
				}
				title = u.Title
			}
		} else if it := e.Doc.Item(t.Section, t.Item); it != nil {
			title = it.Title
		} else {
			return "", false
		}
		return "「" + title + "」（" + name + "）", true
	}
}
