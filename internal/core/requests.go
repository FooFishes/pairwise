package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/check"
	"github.com/FooFishes/pairwise/internal/daemon"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/merge"
	"github.com/FooFishes/pairwise/internal/repo"
	"github.com/FooFishes/pairwise/internal/store"
)

const (
	kindAsk    = pairv1.InteractionKind_INTERACTION_KIND_ASK
	kindReview = pairv1.InteractionKind_INTERACTION_KIND_REVIEW

	statePending   = pairv1.InteractionState_INTERACTION_STATE_PENDING
	stateAnswered  = pairv1.InteractionState_INTERACTION_STATE_ANSWERED
	stateSkipped   = pairv1.InteractionState_INTERACTION_STATE_SKIPPED
	stateCancelled = pairv1.InteractionState_INTERACTION_STATE_CANCELLED
)

// review 每个区块的判定.
const (
	outcomeNoted     = "noted"
	outcomeEdited    = "edited"
	outcomeConfirmed = "confirmed"
	outcomePending   = "pending"
	outcomeUntouched = "untouched"
)

// Ask 校验决策卡片并创建 ask 请求后立即返回, 阻塞发生在 Wait.
func (w *Workspace) Ask(ctx context.Context, req *pairv1.AskRequest) (*pairv1.AskResponse, error) {
	if strings.TrimSpace(req.Title) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "决策卡片缺少标题。\n修复操作：补充一句话概括待决策问题的 title 后重新提交")
	}
	ix, branch, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	d, err := doc.Parse([]byte(req.Body), 0)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("决策卡片正文无法解析：%v。\n修复操作：按上述原因修正正文后重新提交", err))
	}
	var errs []string
	for _, dg := range check.Card(ix, d, req.Targets, req.DefaultOption) {
		if dg.Severity == doc.SeverityError {
			errs = append(errs, fmt.Sprintf("- 正文第 %d 行：%s\n  修复操作：%s", dg.Line, dg.Message, dg.Fix))
		}
	}
	if len(errs) > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "决策卡片未通过校验，未提交：\n"+strings.Join(errs, "\n"))
	}
	r, err := w.create(&pairv1.Interaction{
		Kind:    kindAsk,
		Session: req.Session,
		Branch:  branch,
		Title:   req.Title,
		Ask:     toCard(d, req),
	})
	if err != nil {
		return nil, err
	}
	return &pairv1.AskResponse{Request: r}, nil
}

// Review 创建过目请求后立即返回: 记录各目标区块的原文、状态与待核对条目数作为过目起点.
// 目标是文档 ID 时取整篇的全部区块.
func (w *Workspace) Review(ctx context.Context, req *pairv1.ReviewRequest) (*pairv1.ReviewResponse, error) {
	if len(req.Targets) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			"审阅请求缺少目标。\n修复操作：至少指定一个文档 ID 或 `<doc>#<sec>`，例如 `pair review discover#list`")
	}
	ix, branch, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	spec := &pairv1.ReviewSpec{Message: req.Message, Targets: req.Targets}
	for _, target := range req.Targets {
		t, err := parseTarget(target)
		if err != nil {
			return nil, err
		}
		e, err := findDoc(ix, t.Doc)
		if err != nil {
			return nil, err
		}
		secs := e.Doc.Sections
		if t.Section != "" {
			_, s, err := findSection(ix, target)
			if err != nil {
				return nil, err
			}
			secs = []*doc.Section{s}
		}
		for _, s := range secs {
			st := doc.Target{Doc: e.ID, Section: s.ID}.String()
			if s.ID == "" || slices.ContainsFunc(spec.Sections, func(x *pairv1.ReviewSection) bool { return x.Target == st }) {
				continue
			}
			spec.Sections = append(spec.Sections, &pairv1.ReviewSection{
				Target:     st,
				Content:    string(e.Doc.Text(s.Span)),
				Status:     pairv1.SectionStatus(e.Doc.Status(s)),
				PointCount: int32(len(e.Doc.Pending(s))),
			})
		}
	}
	title := req.Title
	if strings.TrimSpace(title) == "" {
		title = "审阅 " + strings.Join(req.Targets, "、")
	}
	r, err := w.create(&pairv1.Interaction{Kind: kindReview, Session: req.Session, Branch: branch, Title: title, Review: spec})
	if err != nil {
		return nil, err
	}
	return &pairv1.ReviewResponse{Request: r}, nil
}

// create 保存新请求, 推送 request_changed 并发出桌面通知.
func (w *Workspace) create(r *pairv1.Interaction) (*pairv1.Interaction, error) {
	r, err := w.store.CreateRequest(r)
	if err != nil {
		return nil, err
	}
	w.emit(&pairv1.Event{Type: evRequestChanged, Branch: r.Branch, Ids: []string{r.Id}})
	kind := "待决策"
	if r.Kind == kindReview {
		kind = "待审阅"
	}
	daemon.Notify(kind+" · "+filepath.Base(w.repo.Root()), r.Title)
	return r, nil
}

// Wait 阻塞到请求结束、超时或调用方断开. 超时返回仍为 pending 的请求, 不算错误.
// 调用方断开且 cancel_on_disconnect 时把仍在等待的请求标为 cancelled; 常驻进程关闭导致的断开不算取消,
// 返回 Unavailable 让调用方重连后续等.
func (w *Workspace) Wait(ctx context.Context, req *pairv1.WaitRequest) (*pairv1.WaitResponse, error) {
	var timeout <-chan time.Time
	if req.TimeoutSecs > 0 {
		t := time.NewTimer(time.Duration(req.TimeoutSecs) * time.Second)
		defer t.Stop()
		timeout = t.C
	}
	// 先取通道再读状态: 读到 pending 之后的结束一定会关闭这个通道.
	closed := w.closedCh(req.Id)
	r, err := w.store.Request(req.Id)
	if err != nil || r.State != statePending {
		w.dropCh(req.Id, closed)
		if err != nil {
			return nil, requestErr(req.Id, err)
		}
		return &pairv1.WaitResponse{Request: r}, nil
	}
	select {
	case <-closed:
	case <-timeout:
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), daemon.ErrShutdown) {
			return nil, connect.NewError(connect.CodeUnavailable, daemon.ErrShutdown.Error())
		}
		if req.CancelOnDisconnect {
			if _, err := w.close(req.Id, stateCancelled, nil); err != nil && !errors.Is(err, store.ErrClosed) {
				return nil, err
			}
		}
		return nil, connect.NewError(connect.CodeCanceled, ctx.Err().Error())
	}
	if r, err = w.store.Request(req.Id); err != nil {
		return nil, err
	}
	return &pairv1.WaitResponse{Request: r}, nil
}

// closedCh 返回请求结束时关闭的通道, 同一请求的等待者共用一个.
func (w *Workspace) closedCh(id string) chan struct{} {
	w.reqMu.Lock()
	defer w.reqMu.Unlock()
	ch, ok := w.closed[id]
	if !ok {
		ch = make(chan struct{})
		w.closed[id] = ch
	}
	return ch
}

// dropCh 移除不存在或已结束的请求的通道, 不会再有人关闭它. 仍在等待的请求的通道由 close 移除.
func (w *Workspace) dropCh(id string, ch chan struct{}) {
	w.reqMu.Lock()
	defer w.reqMu.Unlock()
	if w.closed[id] == ch {
		delete(w.closed, id)
	}
}

// close 把 pending 请求置为终态, 唤醒等待者并推送 request_changed.
func (w *Workspace) close(id string, state pairv1.InteractionState, answer *pairv1.Answer) (*pairv1.Interaction, error) {
	r, err := w.store.CloseRequest(id, state, answer)
	if err != nil {
		return r, err
	}
	w.reqMu.Lock()
	if ch, ok := w.closed[id]; ok {
		close(ch)
		delete(w.closed, id)
	}
	w.reqMu.Unlock()
	w.emit(&pairv1.Event{Type: evRequestChanged, Branch: r.Branch, Ids: []string{id}})
	return r, nil
}

// Respond 记录开发者在工作台的回应. ask 三选一: 选方案 (可附备注)、自定义回复、按默认 / 暂不决定;
// review 带总体意见、随审阅送达的意见与随审阅确认的区块, 服务端按过目起点计算每个区块的判定; 两者都可以取消.
func (w *Workspace) Respond(ctx context.Context, req *pairv1.RespondRequest) (*pairv1.RespondResponse, error) {
	r, err := w.store.Request(req.Id)
	if err != nil {
		return nil, requestErr(req.Id, err)
	}
	if r.State != statePending {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf("请求「%s」已结束。\n修复操作：重新载入等待列表", req.Id))
	}
	state, answer := stateCancelled, (*pairv1.Answer)(nil)
	if !req.Cancel {
		switch r.Kind {
		case kindAsk:
			state, answer, err = askAnswer(r.Ask, req)
		case kindReview:
			state = stateAnswered
			answer, err = w.reviewAnswer(ctx, r.Review, req)
		}
		if err != nil {
			return nil, err
		}
	}
	r, err = w.close(req.Id, state, answer)
	if errors.Is(err, store.ErrClosed) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf("请求「%s」已结束。\n修复操作：重新载入等待列表", req.Id))
	}
	if err != nil {
		return nil, err
	}
	if notes := r.GetAnswer().GetNotes(); len(notes) > 0 {
		var ids []string
		for _, n := range notes {
			ids = append(ids, n.Id)
		}
		w.emit(&pairv1.Event{Type: evNoteChanged, Ids: ids})
	}
	return &pairv1.RespondResponse{Request: r}, nil
}

// askAnswer 校验 ask 的回应只取一种: 方案、自定义回复或跳过.
func askAnswer(card *pairv1.AskCard, req *pairv1.RespondRequest) (pairv1.InteractionState, *pairv1.Answer, error) {
	n := 0
	for _, set := range []bool{len(req.Picks) > 0, strings.TrimSpace(req.Reply) != "", req.Skip} {
		if set {
			n++
		}
	}
	if n != 1 {
		return 0, nil, connect.NewError(connect.CodeInvalidArgument, "回应必须且只能是选择方案、自定义回复或跳过决策之一。\n修复操作：仅保留其中一种回应方式后重试")
	}
	switch {
	case req.Skip:
		return stateSkipped, &pairv1.Answer{}, nil
	case len(req.Picks) > 0:
		for _, id := range req.Picks {
			if !slices.ContainsFunc(card.Options, func(o *pairv1.BlockItem) bool { return o.Id == id }) {
				return 0, nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("决策卡片中不存在方案「%s」。\n修复操作：重新载入后选择卡片中的有效方案", id))
			}
		}
		if len(req.Picks) > 1 && !card.Multiple {
			return 0, nil, connect.NewError(connect.CodeInvalidArgument, "该决策只能选择一个方案。\n修复操作：仅保留一个方案后重试")
		}
		a := &pairv1.Answer{Note: req.Note}
		for _, o := range card.Options {
			if slices.Contains(req.Picks, o.Id) {
				a.Picks = append(a.Picks, &pairv1.Pick{Id: o.Id, Title: o.Title})
			}
		}
		return stateAnswered, a, nil
	}
	return stateAnswered, &pairv1.Answer{Reply: req.Reply}, nil
}

// reviewAnswer 确认随回应确认的区块, 按过目起点为每个目标区块给出判定, 并带回送达的意见与各文档的最新 base.
func (w *Workspace) reviewAnswer(ctx context.Context, spec *pairv1.ReviewSpec, req *pairv1.RespondRequest) (*pairv1.Answer, error) {
	notes, err := w.queuedNotes(req.NoteIds)
	if err != nil {
		return nil, err
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	ix, err := w.confirmSeen(ctx, spec, req.Confirm)
	if err != nil {
		return nil, err
	}
	// 回应中的意见按送达后的样子记下, 意见队列在请求结束的同一事务中更新.
	for _, n := range notes {
		n.State, n.Method, n.DeliveredAt = pairv1.NoteState_NOTE_STATE_DELIVERED, pairv1.NoteMethod_NOTE_METHOD_REVIEW, time.Now().UnixMilli()
	}
	answer := &pairv1.Answer{Comment: req.Comment, Notes: notes}
	for _, s := range spec.Sections {
		t, _ := doc.ParseTarget(s.Target)
		var cur *doc.Section
		e := ix.Doc(t.Doc)
		if e != nil && e.Doc != nil {
			cur = e.Doc.Section(t.Section)
		}
		out := &pairv1.ReviewOutcome{Target: s.Target, Outcome: outcomeUntouched}
		var now []byte
		pending := false
		if cur != nil {
			now = e.Doc.Text(cur.Span)
			pending = e.Doc.Status(cur) != doc.StatusConfirmed || len(e.Doc.Pending(cur)) > 0
		}
		edited := !slices.Equal(doc.Normalize([]byte(s.Content)), doc.Normalize(now))
		if edited {
			out.Diff = merge.Diff("审阅起点/"+s.Target, "当前/"+s.Target, []byte(s.Content), now)
		}
		switch {
		case slices.ContainsFunc(notes, func(n *pairv1.Note) bool { return n.Place.Doc == t.Doc && n.Place.Section == t.Section }):
			out.Outcome = outcomeNoted
		case edited:
			out.Outcome = outcomeEdited
		case pending:
			out.Outcome = outcomePending
		case cur != nil && (s.Status != pairv1.SectionStatus_SECTION_STATUS_CONFIRMED || s.PointCount > 0):
			out.Outcome = outcomeConfirmed
		}
		answer.Sections = append(answer.Sections, out)
		if e != nil && !slices.ContainsFunc(answer.Bases, func(b *pairv1.DocBase) bool { return b.DocId == e.ID }) {
			base, err := w.putBase(ix, e)
			if err != nil {
				return nil, err
			}
			answer.Bases = append(answer.Bases, &pairv1.DocBase{DocId: e.ID, Base: base})
		}
	}
	return answer, nil
}

// queuedNotes 取出随审阅送达的意见, 按写下的顺序排列. 有意见已删除或已送达时拒绝.
func (w *Workspace) queuedNotes(ids []string) ([]*pairv1.Note, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := w.store.Notes()
	if err != nil {
		return nil, err
	}
	notes := slices.DeleteFunc(all, func(n *pairv1.Note) bool {
		return n.State != pairv1.NoteState_NOTE_STATE_QUEUED || !slices.Contains(ids, n.Id)
	})
	if len(notes) != len(ids) {
		return nil, connect.NewError(connect.CodeAborted, "部分意见已被删除或送达。\n修复操作：重新载入后再次提交")
	}
	return notes, nil
}

// confirmSeen 确认开发者看到的区块, 返回确认后的索引. 全部校验在写入之前完成: 有区块的内容已不是开发者看到的那一版时一个也不确认.
// 调用方持有 wmu.
func (w *Workspace) confirmSeen(ctx context.Context, spec *pairv1.ReviewSpec, seen []*pairv1.SectionHash) (*repo.Index, error) {
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	docs := map[string][]string{}
	for _, c := range seen {
		if !slices.ContainsFunc(spec.Sections, func(s *pairv1.ReviewSection) bool { return s.Target == c.Target }) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("区块「%s」不在本次审阅范围内。\n修复操作：重新载入后再次提交", c.Target))
		}
		e, s, err := findSection(ix, c.Target)
		if err != nil {
			return nil, err
		}
		if s.Full != c.Hash {
			return nil, connect.NewError(connect.CodeAborted, fmt.Sprintf("「%s」的内容刚刚有变化。\n修复操作：核对最新内容后再次提交", s.Title))
		}
		docs[e.ID] = append(docs[e.ID], s.ID)
	}
	for id, ids := range docs {
		if _, err := w.confirm(ix, ix.Doc(id), ids); err != nil {
			return nil, err
		}
	}
	if len(docs) > 0 {
		ix, _, err = w.sync(ctx)
	}
	return ix, err
}

// ListRequests 按创建顺序列出请求, 默认只列出等待中的.
func (w *Workspace) ListRequests(ctx context.Context, req *pairv1.ListRequestsRequest) (*pairv1.ListRequestsResponse, error) {
	rs, err := w.store.Requests(req.IncludeClosed)
	if err != nil {
		return nil, err
	}
	return &pairv1.ListRequestsResponse{Requests: rs}, nil
}

func requestErr(id string, err error) error {
	if isNotFound(err) {
		return connect.NewError(connect.CodeNotFound, fmt.Sprintf("未找到请求「%s」。\n修复操作：核对请求 ID（形如 r-12）后重试", id))
	}
	return err
}
