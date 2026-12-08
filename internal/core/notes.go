package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/output"
	"github.com/FooFishes/pairwise/internal/repo"
	"github.com/FooFishes/pairwise/internal/store"
)

// AddNote 把开发者写下的意见放进队列. 位置在写下时按当前文档解析并记下标题与原文, 文档之后改动也不影响意见的文字.
func (w *Workspace) AddNote(ctx context.Context, req *pairv1.AddNoteRequest) (*pairv1.AddNoteResponse, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "意见为空。\n修复操作：写下意见后重试")
	}
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	place, err := notePlace(ix, req)
	if err != nil {
		return nil, err
	}
	n, err := w.store.AddNote(place, text)
	if err != nil {
		return nil, err
	}
	w.emit(&pairv1.Event{Type: evNoteChanged, Ids: []string{n.Id}})
	return &pairv1.AddNoteResponse{Note: n}, nil
}

// notePlace 按当前文档解析意见的位置.
func notePlace(ix *repo.Index, req *pairv1.AddNoteRequest) (*pairv1.NotePlace, error) {
	t, err := doc.ParseTarget(req.Target)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	e, err := findDoc(ix, t.Doc)
	if err != nil {
		return nil, err
	}
	d := e.Doc
	p := &pairv1.NotePlace{Doc: e.ID, Kind: pairv1.DocKind(e.Kind), DocTitle: d.Title, Section: t.Section}
	var s *doc.Section
	if t.Section != "" {
		if s = d.Section(t.Section); s == nil {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Sprintf("「%s」中未找到区块「%s」。\n修复操作：重新载入文档后重试", t.Doc, t.Section))
		}
		p.SectionTitle = s.Title
	}
	switch {
	case req.Sketch:
		key := t.Section
		if t.Item != "" {
			key += "/" + t.Item
		}
		found := false
		for _, r := range d.Sketches() {
			if r.Key == key {
				p.SketchTitle, found = r.Title, true
			}
		}
		if !found {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Sprintf("「%s」中未找到这张草图。\n修复操作：重新载入文档后重试", req.Target))
		}
		p.Sketch, p.SketchKey, p.Num = true, key, max(req.Num, 0)
	case req.Point != "":
		if s == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "条目的意见需要区块目标 doc#sec。\n修复操作：重新载入文档后重试")
		}
		path := s.Path(req.Point)
		if path == nil {
			return nil, connect.NewError(connect.CodeAborted, "该条目已被修改或删除。\n修复操作：重新载入文档后重试")
		}
		chain := s.At(path)
		pt := chain[len(chain)-1]
		p.Point, p.Quote, p.Num = pt.Hash, strings.TrimSpace(pt.Text), int32(pt.Num)
		if pt.Text == "" {
			p.Quote = strings.TrimSpace(string(d.Text(pt.Span)))
		}
	case t.Item != "":
		return nil, connect.NewError(connect.CodeInvalidArgument, "小节的意见需要指明条目或草图。\n修复操作：重新载入文档后重试")
	}
	return p, nil
}

// EditNote 改写队列中的意见.
func (w *Workspace) EditNote(_ context.Context, req *pairv1.EditNoteRequest) (*pairv1.EditNoteResponse, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "意见为空。\n修复操作：不再需要这条意见时删除它")
	}
	n, err := w.store.EditNote(req.Id, text)
	if err != nil {
		return nil, noteErr(req.Id, err)
	}
	w.emit(&pairv1.Event{Type: evNoteChanged, Ids: []string{n.Id}})
	return &pairv1.EditNoteResponse{Note: n}, nil
}

// DeleteNote 删除队列中的意见.
func (w *Workspace) DeleteNote(_ context.Context, req *pairv1.DeleteNoteRequest) (*pairv1.DeleteNoteResponse, error) {
	if err := w.store.DeleteNote(req.Id); err != nil {
		return nil, noteErr(req.Id, err)
	}
	w.emit(&pairv1.Event{Type: evNoteChanged, Ids: []string{req.Id}})
	return &pairv1.DeleteNoteResponse{}, nil
}

func noteErr(id string, err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, fmt.Sprintf("未找到意见 %s。\n修复操作：重新载入意见列表", id))
	case errors.Is(err, store.ErrClosed):
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf("意见 %s 已送达，不能再修改或删除。\n修复操作：重新载入意见列表", id))
	}
	return err
}

// ListNotes 列出全部意见, 新的在前; 未送出的意见按写下的顺序整理成文字.
func (w *Workspace) ListNotes(context.Context, *pairv1.ListNotesRequest) (*pairv1.ListNotesResponse, error) {
	notes, err := w.store.Notes()
	if err != nil {
		return nil, err
	}
	resp := &pairv1.ListNotesResponse{}
	var queued []*pairv1.Note
	for i := len(notes) - 1; i >= 0; i-- {
		resp.Notes = append(resp.Notes, notes[i])
	}
	for _, n := range notes {
		if n.State == pairv1.NoteState_NOTE_STATE_QUEUED {
			queued = append(queued, n)
			resp.TextIds = append(resp.TextIds, n.Id)
		}
	}
	if len(queued) > 0 {
		resp.Text = output.Notes(queued)
	}
	return resp, nil
}

// DeliverNotes 把意见标为已送达. 送达即结束, 不要求 Agent 登记结果.
func (w *Workspace) DeliverNotes(_ context.Context, req *pairv1.DeliverNotesRequest) (*pairv1.DeliverNotesResponse, error) {
	if req.Method == pairv1.NoteMethod_NOTE_METHOD_UNSPECIFIED {
		return nil, connect.NewError(connect.CodeInvalidArgument, "未指定送出方式。\n修复操作：method 取 COPY")
	}
	notes, err := w.store.DeliverNotes(req.Ids, req.Method)
	if err != nil {
		return nil, err
	}
	if len(notes) > 0 {
		var ids []string
		for _, n := range notes {
			ids = append(ids, n.Id)
		}
		w.emit(&pairv1.Event{Type: evNoteChanged, Ids: ids})
	}
	return &pairv1.DeliverNotesResponse{Notes: notes}, nil
}
