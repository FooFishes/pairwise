package core

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
)

// SetGroup 设置文档所属的分组: 只改 Frontmatter 的 group 键, 正文与区块的状态不变.
func (w *Workspace) SetGroup(ctx context.Context, req *pairv1.SetGroupRequest) (*pairv1.SetGroupResponse, error) {
	name := strings.TrimSpace(req.Group)
	if strings.ContainsAny(name, "\r\n") {
		return nil, connect.NewError(connect.CodeInvalidArgument, "分组名称不能换行。\n修复操作：改用单行的名称")
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	e, err := findDoc(ix, req.DocId)
	if err != nil {
		return nil, err
	}
	previous, err := w.putBase(ix, e)
	if err != nil {
		return nil, err
	}
	// 索引中的文档被并发读取, 修改 Frontmatter 前先解析出私有副本.
	d, err := doc.Parse(e.Doc.Raw, e.Kind)
	if err != nil {
		return nil, err
	}
	dirty := d.Front.Group != name
	if dirty {
		d.Front.SetGroup(name)
	}
	raw, err := w.writeFront(e, d, dirty)
	if err != nil {
		return nil, err
	}
	base, err := w.store.PutBase(doc.Bundle(raw, ix.Sketches(e.ID, d)))
	return &pairv1.SetGroupResponse{DocId: e.ID, Base: base, Previous: previous}, err
}
