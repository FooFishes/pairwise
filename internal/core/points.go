package core

import (
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// EditPoint 是工作台对单个条目的操作: 接受待核对条目、从正文移除条目、改写条目自身文字中的一个可改的值 {…}、
// 改写条目自身的文字, 或在同一列表 (表格) 中移动条目.
// 条目以哈希定位, 哈希即内容地址, 条目已变化时找不到并拒绝. 操作前区块为已确认时, 操作后按新的区块哈希刷新
// confirmed_hash; 为待核对时不动 confirmed_hash, 其余未核对的改动仍需确认区块.
func (w *Workspace) EditPoint(ctx context.Context, req *pairv1.EditPointRequest) (*pairv1.EditPointResponse, error) {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	e, sec, err := findSection(ix, req.Target)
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
	s := d.Section(sec.ID)
	path := s.Path(req.Point)
	if path == nil {
		return nil, connect.NewError(connect.CodeAborted, "该条目已被修改或删除。\n修复操作：重新载入文档后重试")
	}
	chain := s.At(path)
	p := chain[len(chain)-1]
	m := metaOf(d, s.ID)
	wasConfirmed := d.Status(s) == doc.StatusConfirmed

	// accepted 是本次移出 pending 的条目在 chain 中的下标: 接受时为条目自身, 改值与改文字时为它或包含它的最近一个待核对条目.
	accepted := -1
	raw := d.Raw
	switch req.Op {
	case pairv1.PointOp_POINT_OP_ACCEPT:
		if !slices.Contains(m.Pending, p.Hash) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "该条目不在待核对中。\n修复操作：重新载入文档")
		}
		accepted = len(chain) - 1
	case pairv1.PointOp_POINT_OP_REMOVE:
		raw = d.Remove(s, p)
	case pairv1.PointOp_POINT_OP_SET_VALUE, pairv1.PointOp_POINT_OP_SET_TEXT:
		if req.Op == pairv1.PointOp_POINT_OP_SET_VALUE {
			raw, err = d.SetValue(p, int(req.Index), req.OldValue, req.Value)
		} else {
			raw, err = d.SetText(p, req.Text)
		}
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("无法修改：%v。\n修复操作：重新载入文档后重试", err))
		}
		for i := len(chain) - 1; i >= 0 && accepted < 0; i-- {
			if slices.Contains(m.Pending, chain[i].Hash) {
				accepted = i
			}
		}
	case pairv1.PointOp_POINT_OP_MOVE:
		siblings := s.Points
		if len(chain) > 1 {
			siblings = chain[len(chain)-2].Children
		}
		if raw, err = d.Move(siblings, path[len(path)-1], int(req.To)); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("无法移动：%v。\n修复操作：重新载入文档后重试", err))
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "未指定条目操作。\n修复操作：op 取 ACCEPT、REMOVE、SET_VALUE、SET_TEXT 或 MOVE")
	}

	nd, err := doc.Parse(raw, e.Kind)
	if err != nil {
		return nil, err
	}
	ns := nd.Section(s.ID)
	moved := slices.Clone(path)
	moved[len(moved)-1] = int(req.To)
	switch {
	case ns == nil,
		req.Op == pairv1.PointOp_POINT_OP_SET_TEXT && doc.Shape(ns.Points) != doc.Shape(s.Points),
		req.Op == pairv1.PointOp_POINT_OP_MOVE && hashAt(ns, moved) != p.Hash:
		return nil, connect.NewError(connect.CodeInvalidArgument, "该操作会改变区块的结构，未写入。\n修复操作：改用区块编辑")
	}
	// 其余待核对条目内容不变, 哈希照旧; 包含被操作条目的上级内容变了, 按路径取新哈希后继续待核对.
	// 被移除条目自身及其下级不再存在.
	var pending []string
	for _, h := range m.Pending {
		q := s.Path(h)
		switch {
		case q == nil:
		// 移动只改变上级条目的内容, 其余条目 (包括被移动的条目) 内容不变, 哈希照旧.
		case req.Op == pairv1.PointOp_POINT_OP_MOVE && (len(q) >= len(path) || !slices.Equal(q, path[:len(q)])):
			pending = append(pending, h)
		case len(q) <= len(path) && slices.Equal(q, path[:len(q)]):
			if len(q)-1 == accepted || len(q) == len(path) && req.Op == pairv1.PointOp_POINT_OP_REMOVE {
				continue
			}
			if c := ns.At(q); c != nil {
				pending = append(pending, c[len(c)-1].Hash)
			}
		case len(q) > len(path) && slices.Equal(path, q[:len(path)]) && req.Op == pairv1.PointOp_POINT_OP_REMOVE:
		default:
			pending = append(pending, h)
		}
	}
	nm := doc.SectionMeta{ConfirmedHash: m.ConfirmedHash, Pending: pending}
	if wasConfirmed {
		covered := nd.Covered(ns, pending)
		nm.ConfirmedHash = doc.Hash(covered)
		if err := w.store.PutConfirmed(nm.ConfirmedHash, doc.Normalize(covered)); err != nil {
			return nil, err
		}
	}
	if setMeta(nd.Front, s.ID, nm) {
		raw = render(nd)
	}
	if err := repo.WriteFileAtomic(e.Path, raw); err != nil {
		return nil, err
	}
	base, err := w.store.PutBase(doc.Bundle(raw, ix.Sketches(e.ID, nd)))
	if err != nil {
		return nil, err
	}
	_, err = w.reload()
	return &pairv1.EditPointResponse{DocId: e.ID, Base: base, Previous: previous}, err
}

// hashAt 返回下标路径上条目的哈希, 路径无效时为空.
func hashAt(s *doc.Section, path []int) string {
	chain := s.At(path)
	if len(chain) == 0 {
		return ""
	}
	return chain[len(chain)-1].Hash
}
