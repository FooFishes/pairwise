package core

import (
	"cmp"
	"context"
	"slices"
	"time"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

// activeWindow 是判断会话正在工作的时间窗: 这段时间内写入过文档的会话算作正在工作.
const activeWindow = 30 * time.Minute

// ListChanges 按时间列出 Agent 最近的改动, 新的在前.
func (w *Workspace) ListChanges(_ context.Context, req *pairv1.ListChangesRequest) (*pairv1.ListChangesResponse, error) {
	limit := int(req.Limit)
	if limit <= 0 {
		limit = 100
	}
	cs, err := w.store.Changes(limit, 0)
	if err != nil {
		return nil, err
	}
	return &pairv1.ListChangesResponse{Changes: cs}, nil
}

// ListSessions 列出正在工作的会话: 最近 30 分钟内写入过文档, 或有等待回应的请求. 会话以 ID 区分,
// 没有会话 ID 的写入 (例如开发者在终端执行的 pair update) 按宿主与工作目录归在一起.
func (w *Workspace) ListSessions(context.Context, *pairv1.ListSessionsRequest) (*pairv1.ListSessionsResponse, error) {
	since := time.Now().Add(-activeWindow).UnixMilli()
	cs, err := w.store.Changes(-1, since)
	if err != nil {
		return nil, err
	}
	reqs, err := w.store.Requests(false)
	if err != nil {
		return nil, err
	}
	byKey := map[string]*pairv1.SessionActivity{}
	var order []*pairv1.SessionActivity
	get := func(ref *pairv1.SessionRef) *pairv1.SessionActivity {
		key := ref.GetId()
		if key == "" {
			key = ref.GetClient() + "\x00" + ref.GetCwd()
		}
		a := byKey[key]
		if a == nil {
			a = &pairv1.SessionActivity{Session: cmp.Or(ref, &pairv1.SessionRef{})}
			byKey[key] = a
			order = append(order, a)
		}
		return a
	}
	// 改动新的在前, 每个会话的文档按最近写入排列.
	for _, c := range cs {
		a := get(c.Session)
		a.LastAt = max(a.LastAt, c.At)
		if !slices.Contains(a.Docs, c.DocId) {
			a.Docs = append(a.Docs, c.DocId)
		}
	}
	for _, r := range reqs {
		a := get(r.Session)
		a.LastAt = max(a.LastAt, r.CreatedAt)
		a.Waiting = append(a.Waiting, r)
	}
	slices.SortStableFunc(order, func(a, b *pairv1.SessionActivity) int { return cmp.Compare(b.LastAt, a.LastAt) })
	return &pairv1.ListSessionsResponse{Sessions: order}, nil
}
