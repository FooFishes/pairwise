package daemon

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/encoding/protojson"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/gen/pair/v1/pairv1connect"
	"github.com/FooFishes/pairwise/preset"
	"github.com/FooFishes/pairwise/web"
)

// tokenTTL 是一次性工作台访问令牌的有效期.
const tokenTTL = 10 * time.Minute

// heartbeat 是 SSE 心跳间隔, 防止空闲连接被中间环节断开.
const heartbeat = 15 * time.Second

// sessionTTL 是工作台会话的有效期. 会话落盘保存, 常驻进程重启后已打开的工作台无需重新换取.
const sessionTTL = 30 * 24 * time.Hour

// newHandler 组装常驻进程的全部 HTTP 端点. Unix Socket 与 TCP 两个监听共用它,
// 只有来自 TCP 监听的请求经过 guard 校验.
func newHandler(h *hub, home string, port int) (http.Handler, error) {
	rpc := connect.NewServer(keepErrorMessage)
	pairv1connect.RegisterDaemonServiceHandler(rpc, h)
	pairv1connect.RegisterPairServiceHandler(rpc, h)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, rpc)
	g := &guard{
		port:   port,
		cookie: fmt.Sprintf("pair_session_%d", port),
		path:   filepath.Join(home, "sessions.json"),
		tokens: map[string]time.Time{},
	}
	if err := g.load(); err != nil {
		return nil, err
	}
	mux.HandleFunc("GET "+EventsPath, events(h))
	mux.HandleFunc("POST "+TokenPath, g.issue)
	// 不带方法限定: "GET /" 与 Connect 挂载的 "/pair.v1.PairService/" 互不包含, 注册时会冲突.
	// 草图预设与工作台分开提供, 包装 pair 的其他显示端同样从这里取用.
	mux.Handle("GET "+PresetPath, http.StripPrefix(PresetPath, http.FileServerFS(preset.FS)))
	mux.Handle("/", ui(web.FS()))
	return g.wrap(mux), nil
}

// keepErrorMessage 把业务实现返回的普通错误 (I/O、git 调用失败等) 转为带原因的 CodeInternal 错误并记入日志.
// Connect 会抹去非 *connect.Error 的错误信息, 否则 CLI 只能输出 "unknown", 无从排查.
func keepErrorMessage(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		err := next(ctx, spec, stream)
		if err == nil || errors.As(err, new(*connect.Error)) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		slog.Error("处理请求失败", "procedure", spec.Procedure, "err", err)
		return connect.NewError(connect.CodeInternal, "常驻进程内部错误："+err.Error()).WithCause(err)
	}
}

// guard 校验工作台侧请求: Host 与 Origin 必须是本机地址, 并持有一次性令牌换来的会话 Cookie.
// 令牌只存内存; 会话保存在 home 下只对当前用户可读的 sessions.json 中, 常驻进程重启后继续有效.
type guard struct {
	port int
	// cookie 是会话 Cookie 名. 浏览器不按端口隔离 Cookie, 名字带上端口以免不同端口上的常驻进程互相覆盖会话.
	cookie string
	// path 是 sessions.json 的路径.
	path string

	mu     sync.Mutex
	tokens map[string]time.Time
	// sessions 记录各会话的签发时间.
	sessions map[string]time.Time
}

// load 读取落盘的会话并丢弃过期的. 文件不存在或内容损坏时从空白开始, 已打开的工作台需重新换取会话.
func (g *guard) load() error {
	g.sessions = map[string]time.Time{}
	data, err := os.ReadFile(g.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &g.sessions); err != nil {
		slog.Warn("工作台会话文件无效，已忽略", "path", g.path, "err", err)
		g.sessions = map[string]time.Time{}
	}
	maps.DeleteFunc(g.sessions, func(_ string, at time.Time) bool { return time.Since(at) >= sessionTTL })
	return nil
}

// save 落盘会话, 调用方持有 mu. 临时文件以 0600 创建, 重命名后其他用户仍不可读.
func (g *guard) save() error {
	data, err := json.Marshal(g.sessions)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(g.path), ".sessions-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), g.path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func (g *guard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(http.LocalAddrContextKey).(net.Addr).Network() == "unix" {
			next.ServeHTTP(w, r)
			return
		}
		if !g.local(r.Host) {
			http.Error(w, "拒绝访问：Host 不是本机地址", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !g.local(strings.TrimPrefix(origin, "http://")) {
			http.Error(w, "拒绝访问：不允许跨站请求", http.StatusForbidden)
			return
		}
		if r.URL.Path == TokenPath {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet && g.redeem(r.URL.Query().Get("token")) {
			g.login(w, r)
			return
		}
		if !g.authorized(r) {
			http.Error(w, "未授权：请执行 `pair serve --open` 打开工作台", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// local 报告 host 是否为 127.0.0.1:<port> 或 localhost:<port>.
func (g *guard) local(host string) bool {
	port := strconv.Itoa(g.port)
	return host == "127.0.0.1:"+port || host == "localhost:"+port
}

// issue 签发一次性令牌, 返回带令牌的工作台地址.
func (g *guard) issue(w http.ResponseWriter, _ *http.Request) {
	token := rand.Text()
	g.mu.Lock()
	maps.DeleteFunc(g.tokens, func(_ string, at time.Time) bool { return time.Since(at) >= tokenTTL })
	g.tokens[token] = time.Now()
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"url": fmt.Sprintf("http://127.0.0.1:%d/?token=%s", g.port, token),
	})
}

// redeem 作废令牌并报告它在作废前是否有效.
func (g *guard) redeem(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	at, ok := g.tokens[token]
	delete(g.tokens, token)
	return ok && time.Since(at) < tokenTTL
}

// login 签发会话 Cookie 并重定向到去掉令牌的地址, 令牌不留在地址栏与历史记录中.
func (g *guard) login(w http.ResponseWriter, r *http.Request) {
	session := rand.Text()
	g.mu.Lock()
	maps.DeleteFunc(g.sessions, func(_ string, at time.Time) bool { return time.Since(at) >= sessionTTL })
	g.sessions[session] = time.Now()
	err := g.save()
	g.mu.Unlock()
	if err != nil {
		// 会话仍在内存中有效, 只是撑不过常驻进程重启.
		slog.Warn("保存工作台会话失败", "err", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     g.cookie,
		Value:    session,
		Path:     "/",
		MaxAge:   int(sessionTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	q := r.URL.Query()
	q.Del("token")
	// path.Clean 去掉开头多余的斜杠, 避免 //host 形式被当作跨站地址.
	target := url.URL{Path: path.Clean(r.URL.Path), RawQuery: q.Encode()}
	http.Redirect(w, r, target.RequestURI(), http.StatusFound)
}

func (g *guard) authorized(r *http.Request) bool {
	c, err := r.Cookie(g.cookie)
	if err != nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	at, ok := g.sessions[c.Value]
	return ok && time.Since(at) < sessionTTL
}

// events 以 SSE 推送事件. 带 ?project=<id> 时订阅单个项目: 先订阅再补发历史, 两步之间追加的事件不会丢失,
// 实时事件中已补发过的序号被跳过; 起点取 Last-Event-ID 请求头, 其次 ?since=. 不带 project 时订阅全部项目
// 与项目登记的实时事件: 各项目的序号互相独立, 不带 id 也不补发, 订阅方重连后整体刷新.
func events(h *hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var (
			live    <-chan *pairv1.Event
			cancel  func()
			backlog []*pairv1.Event
			// last 是已发出的最大序号, 订阅全部项目时不使用.
			last   int64
			scoped = r.URL.Query().Has("project")
		)
		if scoped {
			svc, err := h.service(r.URL.Query().Get("project"))
			if err != nil {
				http.Error(w, err.(*connect.Error).Message(), http.StatusNotFound)
				return
			}
			last, err = strconv.ParseInt(cmp.Or(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("since"), "0"), 10, 64)
			if err != nil {
				http.Error(w, "事件起点必须为整数序号", http.StatusBadRequest)
				return
			}
			live, cancel = svc.Subscribe()
			defer cancel()
			if backlog, err = svc.EventsSince(last); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		} else {
			live, cancel = h.subscribe()
			defer cancel()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		send := func(ev *pairv1.Event) error {
			if scoped && ev.Seq <= last {
				return nil
			}
			data, err := protojson.Marshal(ev)
			if err != nil {
				return err
			}
			if scoped {
				last = ev.Seq
				_, err = fmt.Fprintf(w, "id: %d\n", ev.Seq)
			}
			if err == nil {
				_, err = fmt.Fprintf(w, "data: %s\n\n", data)
			}
			return err
		}
		for _, ev := range backlog {
			if send(ev) != nil {
				return
			}
		}
		rc := http.NewResponseController(w)
		tick := time.NewTicker(heartbeat)
		defer tick.Stop()
		for {
			if rc.Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case ev, ok := <-live:
				// 订阅通道关闭时结束响应, 客户端重连.
				if !ok || send(ev) != nil {
					return
				}
			case <-tick.C:
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					return
				}
			}
		}
	}
}

// ui 提供内嵌的工作台前端. 不是文件的路径回退到 index.html, 交给前端路由.
func ui(fsys fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if _, err := fs.Stat(fsys, "index.html"); err != nil {
			http.Error(w, "工作台前端尚未构建", http.StatusServiceUnavailable)
			return
		}
		// 草图在 srcdoc 的 iframe 里运行, 草图自己的内容安全策略管不到 iframe 的跳转.
		// 工作台页面禁止子框架加载任何地址, srcdoc 不受影响, 草图把 iframe 导航到别处时被拦截.
		w.Header().Set("Content-Security-Policy", "frame-src 'none'")
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if fi, err := fs.Stat(fsys, name); err != nil || !fi.Mode().IsRegular() {
			name = "index.html"
		}
		http.ServeFileFS(w, r, fsys, name)
	}
}
