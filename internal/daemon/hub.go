package daemon

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/fsnotify/fsnotify"
	"github.com/gofrs/flock"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/gen/pair/v1/pairv1connect"
	"github.com/FooFishes/pairwise/internal/gitx"
	"github.com/FooFishes/pairwise/internal/repo"
)

// subBuffer 是每个全局订阅者的事件缓冲; 缓冲写满说明订阅者跟不上, 关闭其通道让它重连后整体刷新.
const subBuffer = 64

// dirLimit 是 ListDirs 单次返回的目录数上限.
const dirLimit = 50

// EvProjectsChanged 是项目登记变化的事件类型, 不属于任何项目.
const EvProjectsChanged = "projects_changed"

// ProjectID 返回工作树根路径对应的项目 ID: 路径 SHA-256 的前 12 位. 同一路径的 ID 始终不变.
func ProjectID(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:6])
}

// hub 是常驻进程的全部状态: 项目登记与已打开的项目. 它实现 DaemonService,
// 并把 PairService 的请求按 project 字段转给对应项目的业务实现.
type hub struct {
	baseCtx context.Context
	home    string
	// access 是工作台的访问设置, 提供端口与根地址.
	access     *access
	startedAt  time.Time
	newService NewService

	// mu 保护 projects 及其中各项目的字段, 打开与关闭项目期间持有.
	mu       sync.Mutex
	projects map[string]*project

	// subMu 保护全局事件的订阅者.
	subMu sync.Mutex
	subs  map[chan *pairv1.Event]struct{}

	done     chan struct{}
	doneOnce sync.Once
}

var (
	_ pairv1connect.DaemonServiceHandler = (*hub)(nil)
	_ pairv1connect.PairServiceHandler   = (*hub)(nil)
)

// project 是一个登记的工作树. 项目按需打开: svc 非空时已打开, err 是最近一次打开失败的原因.
type project struct {
	id      string
	root    string
	addedAt int64

	svc Service
	err error
	// stop 结束文件监听与事件转发, 关闭业务实现并释放工作树锁.
	stop func()
}

// entry 是 projects.json 中的一条登记.
type entry struct {
	Root    string `json:"root"`
	AddedAt int64  `json:"added_at"`
}

func newHub(baseCtx context.Context, home string, access *access, startedAt time.Time, newService NewService) (*hub, error) {
	h := &hub{
		baseCtx:    baseCtx,
		home:       home,
		access:     access,
		startedAt:  startedAt,
		newService: newService,
		projects:   map[string]*project{},
		subs:       map[chan *pairv1.Event]struct{}{},
		done:       make(chan struct{}),
	}
	data, err := os.ReadFile(h.registryPath())
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("%s 格式无效：%w。\n修复操作：删除该文件后重试，项目会在下次使用时重新登记", h.registryPath(), err)
	}
	for _, e := range entries {
		id := ProjectID(e.Root)
		h.projects[id] = &project{id: id, root: e.Root, addedAt: e.AddedAt}
	}
	return h, nil
}

func (h *hub) registryPath() string {
	return filepath.Join(h.home, "projects.json")
}

// save 写回项目登记, 调用方持有 mu.
func (h *hub) save() error {
	entries := make([]entry, 0, len(h.projects))
	for _, p := range h.sorted() {
		entries = append(entries, entry{Root: p.root, AddedAt: p.addedAt})
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return repo.WriteFileAtomic(h.registryPath(), append(data, '\n'))
}

// sorted 按名称再按路径排列全部项目, 调用方持有 mu.
func (h *hub) sorted() []*project {
	list := make([]*project, 0, len(h.projects))
	for _, p := range h.projects {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b *project) int {
		return cmp.Or(strings.Compare(strings.ToLower(filepath.Base(a.root)), strings.ToLower(filepath.Base(b.root))),
			strings.Compare(a.root, b.root))
	})
	return list
}

// ensure 使项目处于已打开状态, 调用方持有 mu. 打开失败的项目每次都重试: 目录可能已恢复或完成初始化.
// 已打开的项目只在根目录消失时关闭; .pair/ 暂时不存在 (如切到没有它的分支) 不影响等待中的请求.
func (h *hub) ensure(p *project) error {
	if p.svc != nil {
		if _, err := os.Stat(p.root); err == nil {
			return nil
		}
		p.stop()
		p.svc, p.stop = nil, nil
	}
	failed := p.err != nil
	p.err = h.open(p)
	// 已登记的项目在能否打开之间变化时通知工作台: 恢复的项目不再显示原因, 目录消失的项目显示原因.
	if _, known := h.projects[p.id]; known && failed != (p.err != nil) {
		h.broadcast(&pairv1.Event{Type: EvProjectsChanged, At: time.Now().UnixMilli()})
	}
	return p.err
}

// open 打开项目: 取得工作树锁, 构造业务实现并启动文件监听与事件转发.
func (h *hub) open(p *project) (err error) {
	if _, err := os.Stat(p.root); err != nil {
		return fmt.Errorf("项目目录 %s 已不存在。\n修复操作：执行 `pair project remove %s` 移除该项目", p.root, p.id)
	}
	g, err := gitx.Open(h.baseCtx, p.root)
	if err != nil {
		return err
	}
	if g.Root != p.root {
		return fmt.Errorf("%s 已不是工作树根目录。\n修复操作：执行 `pair project remove %s` 移除该项目", p.root, p.id)
	}
	pairDir := filepath.Join(p.root, repo.Dir)
	if _, err := os.Stat(pairDir); errors.Is(err, fs.ErrNotExist) {
		return repo.ErrNotInitialized
	}
	// 工作树的运行态只能由一个常驻进程托管: 等待者驻留在内存中, 两个进程共用同一份数据库会互相看不到对方的等待者.
	// 锁文件沿用旧版每工作树常驻进程的路径, 残留的旧进程同样会被发现.
	stateDir := filepath.Join(g.GitDir, "pair")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(stateDir, "daemon.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("工作树 %s 正由另一个常驻进程托管（%s 不同的实例，或旧版本残留的进程）。\n修复操作：执行 `pkill -f 'pair daemon'` 结束全部常驻进程后重试，常驻进程会在下次使用时自动拉起", p.root, HomeEnv)
	}
	defer func() {
		if err != nil {
			_ = lock.Unlock()
		}
	}()
	svc, err := h.newService(h.baseCtx, p.root)
	if err != nil {
		return err
	}
	w, err := fsnotify.NewWatcher()
	if err == nil {
		err = watchPaths(w, pairDir, g.HeadPath())
	}
	if err != nil {
		if w != nil {
			_ = w.Close()
		}
		_ = svc.Close()
		return err
	}
	svc.SetUIURL(h.access.base() + "/#/p/" + p.id)

	// 事件转发在返回前完成订阅, 打开之后的事件不会漏掉.
	events, unsubscribe := svc.Subscribe()
	ctx, cancel := context.WithCancel(h.baseCtx)
	var wg sync.WaitGroup
	wg.Go(func() { watch(ctx, w, pairDir, g.HeadPath(), svc) })
	wg.Go(func() { h.forward(ctx, svc, events, unsubscribe) })
	p.svc = svc
	p.stop = func() {
		cancel()
		wg.Wait()
		_ = w.Close()
		_ = svc.Close()
		_ = lock.Unlock()
	}
	return nil
}

// forward 把项目的事件转给全局订阅者, 直到 ctx 结束. 订阅通道因缓冲写满被关闭时重新订阅.
func (h *hub) forward(ctx context.Context, svc Service, events <-chan *pairv1.Event, unsubscribe func()) {
	for {
		select {
		case <-ctx.Done():
			unsubscribe()
			return
		case ev, ok := <-events:
			if ok {
				h.broadcast(ev)
			} else {
				events, unsubscribe = svc.Subscribe()
			}
		}
	}
}

// broadcast 非阻塞地把事件扇出给全局订阅者.
func (h *hub) broadcast(ev *pairv1.Event) {
	h.subMu.Lock()
	defer h.subMu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// subscribe 订阅全部项目与项目登记此后的事件, cancel 后通道关闭.
func (h *hub) subscribe() (<-chan *pairv1.Event, func()) {
	ch := make(chan *pairv1.Event, subBuffer)
	h.subMu.Lock()
	h.subs[ch] = struct{}{}
	h.subMu.Unlock()
	return ch, func() {
		h.subMu.Lock()
		defer h.subMu.Unlock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// service 返回项目的业务实现, 未打开时先打开.
func (h *hub) service(id string) (Service, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.projects[id]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound,
			fmt.Sprintf("项目 %q 未登记。\n修复操作：在项目目录中执行 `pair project add` 后重试", id))
	}
	if err := h.ensure(p); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return p.svc, nil
}

// close 关闭全部已打开的项目.
func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.projects {
		if p.stop != nil {
			p.stop()
			p.svc, p.stop = nil, nil
		}
	}
}

func view(p *project) *pairv1.Project {
	out := &pairv1.Project{Id: p.id, Root: p.root, Name: filepath.Base(p.root), AddedAt: p.addedAt}
	if p.err != nil {
		out.Error = p.err.Error()
	}
	return out
}

// ---------- DaemonService ----------

// Ping 返回进程信息, 供 CLI 校验构建指纹.
func (h *hub) Ping(context.Context, *pairv1.PingRequest) (*pairv1.PingResponse, error) {
	return &pairv1.PingResponse{
		Version:     Version,
		Fingerprint: Fingerprint(),
		Pid:         int32(os.Getpid()),
		Port:        int32(h.access.port),
		StartedAt:   h.startedAt.UnixMilli(),
	}, nil
}

// Shutdown 通知常驻进程退出.
func (h *hub) Shutdown(context.Context, *pairv1.ShutdownRequest) (*pairv1.ShutdownResponse, error) {
	h.doneOnce.Do(func() { close(h.done) })
	return &pairv1.ShutdownResponse{}, nil
}

// OpenProject 定位 dir 所在的工作树并打开其项目, 尚未登记时登记. 无法打开的工作树不会被登记.
func (h *hub) OpenProject(ctx context.Context, req *pairv1.OpenProjectRequest) (*pairv1.OpenProjectResponse, error) {
	dir, err := expandHome(req.Dir)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(dir) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("项目目录 %q 必须是绝对路径或以 ~ 开头", req.Dir))
	}
	g, err := gitx.Open(ctx, dir)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if req.Init {
		if _, _, err := repo.Init(ctx, g.Root); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "初始化失败："+err.Error())
		}
	}
	id := ProjectID(g.Root)
	h.mu.Lock()
	defer h.mu.Unlock()
	p, known := h.projects[id]
	if !known {
		p = &project{id: id, root: g.Root, addedAt: time.Now().UnixMilli()}
	}
	if err := h.ensure(p); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if !known {
		h.projects[id] = p
		if err := h.save(); err != nil {
			return nil, err
		}
		h.broadcast(&pairv1.Event{Type: EvProjectsChanged, At: time.Now().UnixMilli()})
	}
	return &pairv1.OpenProjectResponse{Project: view(p)}, nil
}

// ListProjects 列出全部登记的项目, 顺带打开尚未打开的项目; 无法打开的项目带原因列出.
func (h *hub) ListProjects(context.Context, *pairv1.ListProjectsRequest) (*pairv1.ListProjectsResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	res := &pairv1.ListProjectsResponse{}
	for _, p := range h.sorted() {
		_ = h.ensure(p)
		res.Projects = append(res.Projects, view(p))
	}
	return res, nil
}

// RemoveProject 取消登记并关闭项目, 不触碰工作树中的任何文件. 还有等待回应的请求时拒绝, 避免等待中的会话悬空.
func (h *hub) RemoveProject(ctx context.Context, req *pairv1.RemoveProjectRequest) (*pairv1.RemoveProjectResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.projects[req.Id]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Sprintf("项目 %q 未登记。\n修复操作：执行 `pair project list` 查看已登记的项目", req.Id))
	}
	if p.svc != nil {
		res, err := p.svc.ListRequests(ctx, &pairv1.ListRequestsRequest{})
		if err != nil {
			return nil, err
		}
		if n := len(res.Requests); n > 0 {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				fmt.Sprintf("项目 %s 还有 %d 条等待回应的请求。\n修复操作：在工作台回应或取消这些请求后重试", filepath.Base(p.root), n))
		}
		p.stop()
	}
	delete(h.projects, req.Id)
	if err := h.save(); err != nil {
		return nil, err
	}
	h.broadcast(&pairv1.Event{Type: EvProjectsChanged, At: time.Now().UnixMilli()})
	return &pairv1.RemoveProjectResponse{}, nil
}

// ListDirs 按路径前缀列出目录. 隐藏目录只在末段以 . 开头时列出, 读不了的目录视为没有结果.
func (h *hub) ListDirs(_ context.Context, req *pairv1.ListDirsRequest) (*pairv1.ListDirsResponse, error) {
	prefix, err := expandHome(cmp.Or(req.Prefix, "~"))
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(prefix) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "路径必须是绝对路径或以 ~ 开头")
	}
	dir, base := prefix, ""
	if !os.IsPathSeparator(prefix[len(prefix)-1]) {
		dir, base = filepath.Split(prefix)
	}
	des, _ := os.ReadDir(dir)
	res := &pairv1.ListDirsResponse{}
	for _, de := range des {
		name := de.Name()
		if strings.HasPrefix(name, ".") != strings.HasPrefix(base, ".") ||
			!strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) {
			continue
		}
		path := filepath.Join(dir, name)
		// 跟随符号链接判断是否为目录.
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
			continue
		}
		fi, err := os.Stat(filepath.Join(path, repo.Dir))
		res.Dirs = append(res.Dirs, &pairv1.Dir{Path: path, Name: name, Initialized: err == nil && fi.IsDir()})
		if len(res.Dirs) == dirLimit {
			break
		}
	}
	return res, nil
}

// expandHome 把开头的 ~ 展开为用户主目录, 工作台中输入的路径与 shell 中的写法一致. 末尾的分隔符原样保留.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return home + string(filepath.Separator) + strings.TrimPrefix(path[1:], "/"), nil
}

// ---------- PairService ----------

// scoped 是携带项目 ID 的请求.
type scoped interface{ GetProject() string }

// route 把请求转给 project 字段指定的项目.
func route[Req scoped, Res any](h *hub, ctx context.Context, req Req, call func(Service, context.Context, Req) (Res, error)) (Res, error) {
	svc, err := h.service(req.GetProject())
	if err != nil {
		var zero Res
		return zero, err
	}
	return call(svc, ctx, req)
}

func (h *hub) Status(ctx context.Context, req *pairv1.StatusRequest) (*pairv1.StatusResponse, error) {
	return route(h, ctx, req, Service.Status)
}

func (h *hub) ListDocs(ctx context.Context, req *pairv1.ListDocsRequest) (*pairv1.ListDocsResponse, error) {
	return route(h, ctx, req, Service.ListDocs)
}

func (h *hub) GetDoc(ctx context.Context, req *pairv1.GetDocRequest) (*pairv1.GetDocResponse, error) {
	return route(h, ctx, req, Service.GetDoc)
}

func (h *hub) Show(ctx context.Context, req *pairv1.ShowRequest) (*pairv1.ShowResponse, error) {
	return route(h, ctx, req, Service.Show)
}

func (h *hub) Search(ctx context.Context, req *pairv1.SearchRequest) (*pairv1.SearchResponse, error) {
	return route(h, ctx, req, Service.Search)
}

func (h *hub) Lookup(ctx context.Context, req *pairv1.LookupRequest) (*pairv1.LookupResponse, error) {
	return route(h, ctx, req, Service.Lookup)
}

func (h *hub) Check(ctx context.Context, req *pairv1.CheckRequest) (*pairv1.CheckResponse, error) {
	return route(h, ctx, req, Service.Check)
}

func (h *hub) Export(ctx context.Context, req *pairv1.ExportRequest) (*pairv1.ExportResponse, error) {
	return route(h, ctx, req, Service.Export)
}

func (h *hub) SectionDiff(ctx context.Context, req *pairv1.SectionDiffRequest) (*pairv1.SectionDiffResponse, error) {
	return route(h, ctx, req, Service.SectionDiff)
}

func (h *hub) Update(ctx context.Context, req *pairv1.UpdateRequest) (*pairv1.UpdateResponse, error) {
	return route(h, ctx, req, Service.Update)
}

func (h *hub) Delete(ctx context.Context, req *pairv1.DeleteRequest) (*pairv1.DeleteResponse, error) {
	return route(h, ctx, req, Service.Delete)
}

func (h *hub) Edit(ctx context.Context, req *pairv1.EditRequest) (*pairv1.EditResponse, error) {
	return route(h, ctx, req, Service.Edit)
}

func (h *hub) EditPoint(ctx context.Context, req *pairv1.EditPointRequest) (*pairv1.EditPointResponse, error) {
	return route(h, ctx, req, Service.EditPoint)
}

func (h *hub) Confirm(ctx context.Context, req *pairv1.ConfirmRequest) (*pairv1.ConfirmResponse, error) {
	return route(h, ctx, req, Service.Confirm)
}

func (h *hub) Undo(ctx context.Context, req *pairv1.UndoRequest) (*pairv1.UndoResponse, error) {
	return route(h, ctx, req, Service.Undo)
}

func (h *hub) Ask(ctx context.Context, req *pairv1.AskRequest) (*pairv1.AskResponse, error) {
	return route(h, ctx, req, Service.Ask)
}

func (h *hub) Review(ctx context.Context, req *pairv1.ReviewRequest) (*pairv1.ReviewResponse, error) {
	return route(h, ctx, req, Service.Review)
}

func (h *hub) Wait(ctx context.Context, req *pairv1.WaitRequest) (*pairv1.WaitResponse, error) {
	return route(h, ctx, req, Service.Wait)
}

func (h *hub) Respond(ctx context.Context, req *pairv1.RespondRequest) (*pairv1.RespondResponse, error) {
	return route(h, ctx, req, Service.Respond)
}

func (h *hub) ListRequests(ctx context.Context, req *pairv1.ListRequestsRequest) (*pairv1.ListRequestsResponse, error) {
	return route(h, ctx, req, Service.ListRequests)
}

func (h *hub) Hook(ctx context.Context, req *pairv1.HookRequest) (*pairv1.HookResponse, error) {
	return route(h, ctx, req, Service.Hook)
}

func (h *hub) AddNote(ctx context.Context, req *pairv1.AddNoteRequest) (*pairv1.AddNoteResponse, error) {
	return route(h, ctx, req, Service.AddNote)
}

func (h *hub) EditNote(ctx context.Context, req *pairv1.EditNoteRequest) (*pairv1.EditNoteResponse, error) {
	return route(h, ctx, req, Service.EditNote)
}

func (h *hub) DeleteNote(ctx context.Context, req *pairv1.DeleteNoteRequest) (*pairv1.DeleteNoteResponse, error) {
	return route(h, ctx, req, Service.DeleteNote)
}

func (h *hub) ListNotes(ctx context.Context, req *pairv1.ListNotesRequest) (*pairv1.ListNotesResponse, error) {
	return route(h, ctx, req, Service.ListNotes)
}

func (h *hub) DeliverNotes(ctx context.Context, req *pairv1.DeliverNotesRequest) (*pairv1.DeliverNotesResponse, error) {
	return route(h, ctx, req, Service.DeliverNotes)
}

func (h *hub) SetGroup(ctx context.Context, req *pairv1.SetGroupRequest) (*pairv1.SetGroupResponse, error) {
	return route(h, ctx, req, Service.SetGroup)
}

func (h *hub) EditSketch(ctx context.Context, req *pairv1.EditSketchRequest) (*pairv1.EditSketchResponse, error) {
	return route(h, ctx, req, Service.EditSketch)
}

func (h *hub) ListChanges(ctx context.Context, req *pairv1.ListChangesRequest) (*pairv1.ListChangesResponse, error) {
	return route(h, ctx, req, Service.ListChanges)
}

func (h *hub) ListSessions(ctx context.Context, req *pairv1.ListSessionsRequest) (*pairv1.ListSessionsResponse, error) {
	return route(h, ctx, req, Service.ListSessions)
}
