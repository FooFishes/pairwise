package core

import (
	"bytes"
	"context"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Undo 撤销工作台的一次写入 (确认、就地编辑、条目操作与草图文字): 把文档与草图恢复到写入前的快照.
// 只有文档仍是那次写入的结果时才恢复, 不覆盖之后的任何改动.
func (w *Workspace) Undo(ctx context.Context, req *pairv1.UndoRequest) (*pairv1.UndoResponse, error) {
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
	base, err := w.putBase(ix, e)
	if err != nil {
		return nil, err
	}
	if base != req.Base {
		return nil, connect.NewError(connect.CodeAborted, "文档之后又有改动，无法撤销。\n修复操作：在文档中直接修改")
	}
	snapshot, err := w.store.GetBase(req.Previous)
	if isNotFound(err) {
		return nil, connect.NewError(connect.CodeNotFound, "写入前的内容已被清理，无法撤销。\n修复操作：在文档中直接修改")
	}
	if err != nil {
		return nil, err
	}
	raw, sketches := doc.SplitBundle(snapshot)
	if !bytes.Equal(raw, e.Doc.Raw) {
		if err := repo.WriteFileAtomic(e.Path, raw); err != nil {
			return nil, err
		}
	}
	if _, err := w.writeSketches(e.ID, ix.Sketches(e.ID, e.Doc), sketches); err != nil {
		return nil, err
	}
	_, err = w.reload()
	return &pairv1.UndoResponse{DocId: e.ID, Base: req.Previous}, err
}
