package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func askRequest(title string) *pairv1.Interaction {
	return &pairv1.Interaction{
		Kind:    pairv1.InteractionKind_INTERACTION_KIND_ASK,
		Session: &pairv1.SessionRef{Id: "s1", Client: "cli", Cwd: "/w"},
		Branch:  "main",
		Title:   title,
		Ask:     &pairv1.AskCard{Body: "正文", Targets: []string{"a#b"}, DefaultOption: "opt-a"},
	}
}

func TestRequests(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	req := must[*pairv1.Interaction](t)
	reqs := must[[]*pairv1.Interaction](t)

	a := req(s.CreateRequest(askRequest("拍板")))
	r := req(s.CreateRequest(&pairv1.Interaction{
		Kind:    pairv1.InteractionKind_INTERACTION_KIND_REVIEW,
		Session: &pairv1.SessionRef{Id: "s2", Client: "claude-code"},
		Branch:  "feat",
		Title:   "过目",
		Review:  &pairv1.ReviewSpec{Targets: []string{"a"}, Sections: []*pairv1.ReviewSection{{Target: "a#b", Content: "## B {#b}\n"}}},
	}))
	if a.Id != "r-1" || r.Id != "r-2" || a.State != pairv1.InteractionState_INTERACTION_STATE_PENDING || a.CreatedAt == 0 ||
		a.Ask.GetDefaultOption() != "opt-a" || a.Session.GetCwd() != "/w" || r.Review.GetSections()[0].GetTarget() != "a#b" || r.Answer != nil {
		t.Fatalf("created = %v, %v", a, r)
	}

	answer := &pairv1.Answer{Picks: []*pairv1.Pick{{Id: "opt-b"}}, Note: "备注"}
	got := req(s.CloseRequest("r-1", pairv1.InteractionState_INTERACTION_STATE_ANSWERED, answer))
	if got.State != pairv1.InteractionState_INTERACTION_STATE_ANSWERED || got.ClosedAt == 0 || got.Answer.GetPicks()[0].Id != "opt-b" {
		t.Fatalf("closed = %v", got)
	}
	// 已结束的请求不能再改, 返回当前状态.
	if got, err := s.CloseRequest("r-1", pairv1.InteractionState_INTERACTION_STATE_CANCELLED, nil); !errors.Is(err, ErrClosed) ||
		got.State != pairv1.InteractionState_INTERACTION_STATE_ANSWERED {
		t.Fatalf("重复结束 = %v, %v", got, err)
	}
	for _, id := range []string{"r-9", "x-1", "r-"} {
		if _, err := s.CloseRequest(id, pairv1.InteractionState_INTERACTION_STATE_CANCELLED, nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("CloseRequest(%q) err = %v", id, err)
		}
		if _, err := s.Request(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Request(%q) err = %v", id, err)
		}
	}

	if got := reqs(s.Requests(false)); len(got) != 1 || got[0].Id != "r-2" {
		t.Errorf("pending = %v", got)
	}
	if got := reqs(s.Requests(true)); len(got) != 2 || got[0].Id != "r-1" {
		t.Errorf("all = %v", got)
	}
}

// TestMigrateFromV2 从重构前的第 2 版表结构升级: 旧表删除, 旧事件清空且序号继续递增.
func TestMigrateFromV2(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "pair.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range migrations[:2] {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO events (data) VALUES ('{"type":"trigger"}'), ('{"type":"drained"}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := open(t, dir)
	if evs := must[[]*pairv1.Event](t)(s.EventsSince(0, 0)); len(evs) != 0 {
		t.Fatalf("旧事件应清空: %v", evs)
	}
	if e := must[*pairv1.Event](t)(s.AppendEvent(&pairv1.Event{Type: "doc_changed"})); e.Seq != 3 {
		t.Fatalf("迁移后 seq = %d", e.Seq)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('feedback', 'bindings', 'turns', 'skips', 'sessions')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("旧表残留 %d, %v", n, err)
	}
	if _, err := s.CreateRequest(askRequest("迁移后")); err != nil {
		t.Fatal(err)
	}
}

func TestEvents(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ev := must[*pairv1.Event](t)
	evs := must[[]*pairv1.Event](t)

	for i, typ := range []string{"doc_changed", "request_changed", "branch_changed"} {
		e := ev(s.AppendEvent(&pairv1.Event{Type: typ, Branch: "main", Ids: []string{"r-1"}}))
		if e.Seq != int64(i+1) || e.At == 0 {
			t.Fatalf("event %d = %v", i, e)
		}
	}

	tests := []struct {
		since int64
		limit int
		want  []int64
	}{
		{0, 0, []int64{1, 2, 3}},
		{1, 0, []int64{2, 3}},
		{1, 1, []int64{2}},
		{3, 10, nil},
	}
	for _, tt := range tests {
		var got []int64
		for _, e := range evs(s.EventsSince(tt.since, tt.limit)) {
			got = append(got, e.Seq)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("EventsSince(%d, %d) = %v, want %v", tt.since, tt.limit, got, tt.want)
		}
	}
	if e := evs(s.EventsSince(1, 1))[0]; e.Type != "request_changed" || e.Branch != "main" || e.Ids[0] != "r-1" || e.At == 0 {
		t.Fatalf("payload = %v", e)
	}

	// 重新打开后序号继续递增, 供 Last-Event-ID 跨重启补发.
	s.Close()
	s = open(t, dir)
	if e := ev(s.AppendEvent(&pairv1.Event{Type: "doc_changed"})); e.Seq != 4 {
		t.Fatalf("重启后 seq = %d", e.Seq)
	}
}

func TestBaseEviction(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	put := must[string](t)

	raw := []byte("# 文档\n")
	sum := sha256.Sum256(raw)
	if h := put(s.PutBase(raw)); h != hex.EncodeToString(sum[:])[:12] {
		t.Fatalf("hash = %s", h)
	}

	// 先写满 baseKeepCount+1 份, 把最早的 5 份改为 8 天前且依次更旧.
	var hashes []string
	for i := range baseKeepCount + 1 {
		hashes = append(hashes, put(s.PutBase(fmt.Appendf(nil, "base %d", i))))
	}
	for i, h := range hashes[:5] {
		old := time.Now().Add(-8*24*time.Hour - time.Duration(5-i)*time.Hour)
		if err := os.Chtimes(filepath.Join(dir, "bases", h), old, old); err != nil {
			t.Fatal(err)
		}
	}
	put(s.PutBase([]byte("newest")))

	// 共 103 份, 最近 100 份之外且超过 7 天的是最旧的 3 份.
	for i, h := range hashes {
		_, err := s.GetBase(h)
		if gone := errors.Is(err, ErrNotFound); gone != (i < 3) {
			t.Errorf("base %d: err = %v", i, err)
		}
	}

	if _, err := s.GetBase("../pair.db"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("非法哈希: %v", err)
	}
	if err := s.PutConfirmed("0123456789ab", []byte("## 标题")); err != nil {
		t.Fatal(err)
	}
	if got := must[[]byte](t)(s.GetConfirmed("0123456789ab")); string(got) != "## 标题" {
		t.Fatalf("confirmed = %q", got)
	}
	if _, err := s.GetConfirmed("ffffffffffff"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("confirmed missing: %v", err)
	}
}

func TestConcurrentWrites(t *testing.T) {
	s := open(t, t.TempDir())
	var mode string
	if err := s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
	const workers, each = 8, 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			for range each {
				if _, err := s.CreateRequest(askRequest("并发")); err != nil {
					errs <- err
					return
				}
				if _, err := s.AppendEvent(&pairv1.Event{Type: "request_changed"}); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := must[[]*pairv1.Interaction](t)(s.Requests(false)); len(got) != workers*each {
		t.Fatalf("requests = %d", len(got))
	}
	if got := must[[]*pairv1.Event](t)(s.EventsSince(0, 0)); len(got) != workers*each || got[len(got)-1].Seq != workers*each {
		t.Fatalf("events = %d", len(got))
	}
}
