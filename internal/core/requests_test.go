package core

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/daemon"
	"github.com/FooFishes/pairwise/internal/doc"
)

const card = "影响 @discover#list.\n\n```compare 方案 {#options}\n#### 发现页剔除 {#opt-a}\n剔除.\n#### 全部保留 {#opt-b}\n保留.\n```\n"

func (w *Workspace) ask(t *testing.T, session, title string) *pairv1.Interaction {
	t.Helper()
	return must(w.Ask(ctx, &pairv1.AskRequest{Session: &pairv1.SessionRef{Id: session, Client: "cli"}, Title: title, Body: card,
		Targets: []string{"discover#list"}, DefaultOption: "opt-a"})).Request
}

// 多个会话各自按请求 ID 等待, 开发者的回应只唤醒对应的等待者.
func TestAskParallelSessions(t *testing.T) {
	w := newWorkspace(t)
	a, b := w.ask(t, "s1", "歇业门店"), w.ask(t, "s2", "排序")
	if a.Id != "r-1" || b.Id != "r-2" || len(a.Ask.Options) != 2 || a.Ask.Options[1].Title != "全部保留" || a.Session.Id != "s1" || a.Branch != "main" {
		t.Fatalf("ask = %v", a)
	}
	var wg sync.WaitGroup
	got := make([]*pairv1.Interaction, 2)
	for i, id := range []string{a.Id, b.Id} {
		wg.Go(func() { got[i] = must(w.Wait(ctx, &pairv1.WaitRequest{Id: id, TimeoutSecs: 10})).Request })
	}
	time.Sleep(50 * time.Millisecond)
	must(w.Respond(ctx, &pairv1.RespondRequest{Id: b.Id, Skip: true}))
	must(w.Respond(ctx, &pairv1.RespondRequest{Id: a.Id, Picks: []string{"opt-b"}, Note: "先保留"}))
	wg.Wait()
	if got[0].State != stateAnswered || got[0].Answer.Picks[0].Title != "全部保留" || got[0].Answer.Note != "先保留" || got[1].State != stateSkipped {
		t.Errorf("wait = %v", got)
	}
	if _, err := w.Respond(ctx, &pairv1.RespondRequest{Id: a.Id, Skip: true}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("重复回应 err = %v", err)
	}
	if st := must(w.Status(ctx, &pairv1.StatusRequest{})); st.Waiting != 0 {
		t.Errorf("waiting = %d", st.Waiting)
	}
}

func TestAskValidation(t *testing.T) {
	w := newWorkspace(t)
	// targets 与 default_option 都可省略.
	must(w.Ask(ctx, &pairv1.AskRequest{Title: "早期", Body: strings.Replace(card, "@discover#list", "列表", 1)}))
	for name, req := range map[string]*pairv1.AskRequest{
		"缺标题":     {Body: card},
		"缺对比块":    {Title: "x", Body: "正文\n"},
		"默认方案不存在": {Title: "x", Body: card, DefaultOption: "opt-c"},
		"目标不可解析":  {Title: "x", Body: card, Targets: []string{"discover#nope"}},
	} {
		if _, err := w.Ask(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "修复操作") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	r := w.ask(t, "s1", "x")
	for name, req := range map[string]*pairv1.RespondRequest{
		"同时选方案与跳过": {Id: r.Id, Picks: []string{"opt-a"}, Skip: true},
		"方案不存在":    {Id: r.Id, Picks: []string{"opt-c"}},
		"单选卡片选多个":  {Id: r.Id, Picks: []string{"opt-a", "opt-b"}},
		"什么都没有":    {Id: r.Id},
	} {
		if _, err := w.Respond(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := w.Wait(ctx, &pairv1.WaitRequest{Id: "r-99"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("不存在的请求 err = %v", err)
	}
}

// 超时与 CLI 断开都不结束请求, 可以续等; 带 cancel_on_disconnect 的等待方断开时请求被取消;
// 常驻进程关闭导致的断开不算取消.
func TestWaitTimeoutAndCancel(t *testing.T) {
	w := newWorkspace(t)
	r := w.ask(t, "s1", "x")
	if got := must(w.Wait(ctx, &pairv1.WaitRequest{Id: r.Id, TimeoutSecs: 1})).Request; got.State != statePending {
		t.Fatalf("超时 = %v", got)
	}

	waitCancelled := func(cause error, onDisconnect bool) error {
		c, cancel := context.WithCancelCause(ctx)
		time.AfterFunc(50*time.Millisecond, func() { cancel(cause) })
		_, err := w.Wait(c, &pairv1.WaitRequest{Id: r.Id, CancelOnDisconnect: onDisconnect})
		return err
	}
	if err := waitCancelled(context.Canceled, false); connect.CodeOf(err) != connect.CodeCanceled || must(w.store.Request(r.Id)).State != statePending {
		t.Fatalf("CLI 断开 err = %v", err)
	}
	if err := waitCancelled(daemon.ErrShutdown, true); connect.CodeOf(err) != connect.CodeUnavailable || must(w.store.Request(r.Id)).State != statePending {
		t.Fatalf("常驻进程关闭 err = %v", err)
	}
	if err := waitCancelled(context.Canceled, true); connect.CodeOf(err) != connect.CodeCanceled {
		t.Fatalf("MCP 断开 err = %v", err)
	}
	if got := must(w.Wait(ctx, &pairv1.WaitRequest{Id: r.Id})).Request; got.State != stateCancelled || got.ClosedAt == 0 {
		t.Errorf("MCP 断开后 = %v", got)
	}

	// 开发者可以取消任意等待中的请求, 含 review.
	rv := must(w.Review(ctx, &pairv1.ReviewRequest{Targets: []string{"discover#list"}})).Request
	if got := must(w.Respond(ctx, &pairv1.RespondRequest{Id: rv.Id, Cancel: true})).Request; got.State != stateCancelled {
		t.Errorf("开发者取消 = %v", got)
	}
}

// review 记录过目起点, 回应时按区块给出判定, 送达意见并带回各文档的最新 base.
func TestReview(t *testing.T) {
	w := newWorkspace(t)
	if _, err := w.Review(ctx, &pairv1.ReviewRequest{}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("缺目标 err = %v", err)
	}
	if _, err := w.Review(ctx, &pairv1.ReviewRequest{Targets: []string{"discover#nope"}}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("区块不存在 err = %v", err)
	}
	must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#stage"}))
	r := must(w.Review(ctx, &pairv1.ReviewRequest{Targets: []string{"discover", "discover#tabs"}, Message: "核对发现页"})).Request
	if r.Title != "审阅 discover、discover#tabs" || len(r.Review.Sections) != 3 || r.Review.Sections[1].Target != "discover#tabs" ||
		r.Review.Sections[1].PointCount != 0 || r.Review.Sections[0].Status != pairv1.SectionStatus_SECTION_STATUS_CONFIRMED {
		t.Fatalf("review = %v", r)
	}

	base := w.showBase(t, "discover")
	must(w.Edit(ctx, &pairv1.EditRequest{Target: "discover#tabs", Base: base, Content: "分类正文, 人改.\n"}))
	must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#list"}))
	note := must(w.AddNote(ctx, &pairv1.AddNoteRequest{Target: "discover#stage", Text: "舞台要写高度"})).Note
	if _, err := w.Respond(ctx, &pairv1.RespondRequest{Id: r.Id, NoteIds: []string{note.Id, "n-99"}}); connect.CodeOf(err) != connect.CodeAborted {
		t.Errorf("意见已不在队列中 err = %v", err)
	}
	got := must(w.Respond(ctx, &pairv1.RespondRequest{Id: r.Id, Comment: "整体可以", NoteIds: []string{note.Id}})).Request
	if n := must(w.ListNotes(ctx, nil)).Notes[0]; n.State != pairv1.NoteState_NOTE_STATE_DELIVERED || n.Method != pairv1.NoteMethod_NOTE_METHOD_REVIEW {
		t.Errorf("送达后的意见 = %v", n)
	}
	if len(got.Answer.Notes) != 1 || got.Answer.Notes[0].Text != "舞台要写高度" {
		t.Errorf("回应中的意见 = %v", got.Answer.Notes)
	}
	want := map[string]string{"discover#stage": outcomeNoted, "discover#tabs": outcomeEdited, "discover#list": outcomeConfirmed}
	for _, o := range got.Answer.Sections {
		if o.Outcome != want[o.Target] || (o.Target == "discover#tabs") != (o.Diff != "") {
			t.Errorf("%s = %v", o.Target, o)
		}
	}
	d := w.read(t, doc.KindModule, "discover")
	if got.State != stateAnswered || got.Answer.Comment != "整体可以" || len(got.Answer.Bases) != 1 || got.Answer.Bases[0].Base != doc.FileHash(d.Raw) {
		t.Errorf("answer = %v", got.Answer)
	}
	if !strings.Contains(got.Answer.Sections[1].Diff, "+分类正文, 人改.") {
		t.Errorf("diff = %s", got.Answer.Sections[1].Diff)
	}
}

// 通过审阅时确认开发者看到的区块; 有区块的内容已经变化时整个回应被拒绝, 一个区块也不确认.
func TestReviewConfirm(t *testing.T) {
	w := newWorkspace(t)
	r := must(w.Review(ctx, &pairv1.ReviewRequest{Targets: []string{"discover"}})).Request
	seen := func() []*pairv1.SectionHash {
		var out []*pairv1.SectionHash
		for _, s := range must(w.GetDoc(ctx, &pairv1.GetDocRequest{Id: "discover"})).Doc.Sections {
			out = append(out, &pairv1.SectionHash{Target: "discover#" + s.Id, Hash: s.Hash})
		}
		return out
	}
	stale := seen()
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#list", Base: w.showBase(t, "discover"), Content: "Agent 改的列表.\n"}))
	if _, err := w.Respond(ctx, &pairv1.RespondRequest{Id: r.Id, Confirm: stale}); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("内容已变化 err = %v", err)
	}
	if n := must(w.Status(ctx, nil)).PendingCount; n != 3 {
		t.Fatalf("拒绝后待核对 = %d", n)
	}
	got := must(w.Respond(ctx, &pairv1.RespondRequest{Id: r.Id, Confirm: seen()})).Request
	want := []string{outcomeConfirmed, outcomeConfirmed, outcomeEdited}
	for i, o := range got.Answer.Sections {
		if o.Outcome != want[i] {
			t.Errorf("%s = %s, 期望 %s", o.Target, o.Outcome, want[i])
		}
	}
	if n := must(w.Status(ctx, nil)).PendingCount; n != 0 {
		t.Errorf("通过后待核对 = %d", n)
	}
}
