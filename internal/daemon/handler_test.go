package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/encoding/protojson"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/gen/pair/v1/pairv1connect"
)

// stubService 是项目业务实现的替身, 只实现传输层与项目管理测试用到的方法, 其余业务接口一律返回未实现.
type stubService struct {
	pairv1connect.UnimplementedPairServiceHandler
	backlog []*pairv1.Event
	// fan 交给常驻进程的事件转发 (打开项目时的首个订阅者), live 交给此后按项目订阅的 SSE 连接.
	fan, live          chan *pairv1.Event
	subscribed         bool
	pending            []*pairv1.Interaction
	reloaded, branched chan struct{}
	closed             atomic.Bool
}

func newStub() *stubService {
	return &stubService{
		fan:      make(chan *pairv1.Event, 8),
		reloaded: make(chan struct{}, 8),
		branched: make(chan struct{}, 8),
	}
}

// Status 模拟业务实现返回的普通错误 (非 *connect.Error).
func (s *stubService) Status(context.Context, *pairv1.StatusRequest) (*pairv1.StatusResponse, error) {
	return nil, errors.New("磁盘已满")
}

func (s *stubService) ListRequests(context.Context, *pairv1.ListRequestsRequest) (*pairv1.ListRequestsResponse, error) {
	return &pairv1.ListRequestsResponse{Requests: s.pending}, nil
}

func (s *stubService) Subscribe() (<-chan *pairv1.Event, func()) {
	if !s.subscribed {
		s.subscribed = true
		return s.fan, func() {}
	}
	return s.live, func() {}
}

func (s *stubService) EventsSince(seq int64) ([]*pairv1.Event, error) {
	return slices.DeleteFunc(slices.Clone(s.backlog), func(ev *pairv1.Event) bool { return ev.Seq <= seq }), nil
}

func (s *stubService) Reload(context.Context)        { notify(s.reloaded) }
func (s *stubService) BranchChanged(context.Context) { notify(s.branched) }
func (s *stubService) SetUIURL(string)               {}
func (s *stubService) Close() error                  { s.closed.Store(true); return nil }

func notify(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// server 是像 Run 一样在真实的 TCP 与 Unix Socket 监听上运行的常驻进程处理逻辑.
type server struct {
	hub *hub
	// base 是 TCP 侧地址, unix 是经 Unix Socket 访问的客户端.
	base string
	unix *http.Client
}

// serve 在 home 上启动处理逻辑, 每次打开项目时由 next 提供业务实现.
func serve(t *testing.T, home string, next func() Service) *server {
	t.Helper()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// Socket 路径受系统长度上限约束, 不用很深的 t.TempDir().
	dir, err := os.MkdirTemp("", "pair")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	unix, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	port := tcp.Addr().(*net.TCPAddr).Port
	h, err := newHub(context.Background(), home, port, time.Now(), func(context.Context, string) (Service, error) { return next(), nil })
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newHandler(h, home, port)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(tcp) }()
	go func() { _ = srv.Serve(unix) }()
	t.Cleanup(func() {
		srv.Close()
		h.close()
	})
	return &server{hub: h, base: fmt.Sprintf("http://127.0.0.1:%d", port), unix: unixClient(sock)}
}

// open 经 OpenProject 登记并打开 dir 所在的项目, 返回项目 ID.
func (s *server) open(t *testing.T, dir string) string {
	t.Helper()
	res, err := s.hub.OpenProject(context.Background(), &pairv1.OpenProjectRequest{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return res.Project.Id
}

// login 以一次性令牌换取会话 Cookie.
func (s *server) login(t *testing.T) (tokenURL string, session *http.Cookie) {
	t.Helper()
	res, err := s.unix.Post("http://pair"+TokenPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var token struct{ URL string }
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !strings.HasPrefix(token.URL, s.base+"/?token=") {
		t.Fatalf("令牌地址 = %q", token.URL)
	}
	res = do(t, browser, http.MethodGet, token.URL, "", "", nil)
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/" {
		t.Fatalf("令牌换 Cookie: %s, Location %q", res.Status, res.Header.Get("Location"))
	}
	c := res.Header.Get("Set-Cookie")
	for _, attr := range []string{"HttpOnly", "SameSite=Strict", "Max-Age=2592000"} {
		if !strings.Contains(c, attr) {
			t.Fatalf("Set-Cookie = %q, 缺少 %s", c, attr)
		}
	}
	return token.URL, res.Cookies()[0]
}

// browser 像浏览器一样经 TCP 访问, 不跟随重定向.
var browser = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func unixClient(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
}

func do(t *testing.T, c *http.Client, method, url, host, origin string, cookie *http.Cookie) *http.Response {
	t.Helper()
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func TestGuard(t *testing.T) {
	home := isolate(t)
	s := serve(t, home, nil)
	port := strings.TrimPrefix(s.base, "http://127.0.0.1:")
	ping := s.base + pairv1connect.DaemonServicePingProcedure
	tokenURL, session := s.login(t)

	// 会话落盘: 常驻进程重启后已打开的工作台继续可用.
	restarted := serve(t, home, nil)
	restartedPing := restarted.base + pairv1connect.DaemonServicePingProcedure
	sameSession := &http.Cookie{Name: "pair_session_" + strings.TrimPrefix(restarted.base, "http://127.0.0.1:"), Value: session.Value}

	tests := []struct {
		name         string
		client       *http.Client
		method, url  string
		host, origin string
		cookie       *http.Cookie
		want         int
	}{
		{"Unix Socket 不校验", s.unix, http.MethodPost, "http://pair" + pairv1connect.DaemonServicePingProcedure, "", "", nil, http.StatusOK},
		{"会话 Cookie", browser, http.MethodPost, ping, "", "", session, http.StatusOK},
		{"重启后会话仍有效", browser, http.MethodPost, restartedPing, "", "", sameSession, http.StatusOK},
		{"localhost 同源", browser, http.MethodPost, ping, "localhost:" + port, "http://localhost:" + port, session, http.StatusOK},
		{"127.0.0.1 同源", browser, http.MethodPost, ping, "", s.base, session, http.StatusOK},
		{"无 Cookie", browser, http.MethodPost, ping, "", "", nil, http.StatusUnauthorized},
		{"伪造 Cookie", browser, http.MethodPost, ping, "", "", &http.Cookie{Name: session.Name, Value: "forged"}, http.StatusUnauthorized},
		{"令牌只能用一次", browser, http.MethodGet, tokenURL, "", "", nil, http.StatusUnauthorized},
		{"伪造令牌", browser, http.MethodGet, s.base + "/?token=forged", "", "", nil, http.StatusUnauthorized},
		{"非本机 Host", browser, http.MethodPost, ping, "evil.example:" + port, "", session, http.StatusForbidden},
		{"其他端口 Host", browser, http.MethodPost, ping, "127.0.0.1:1", "", session, http.StatusForbidden},
		{"跨站 Origin", browser, http.MethodPost, ping, "", "http://evil.example", session, http.StatusForbidden},
		{"TCP 侧不能申请令牌", browser, http.MethodPost, s.base + TokenPath, "", "", session, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := do(t, tt.client, tt.method, tt.url, tt.host, tt.origin, tt.cookie).StatusCode; got != tt.want {
				t.Errorf("状态码 = %d, 期望 %d", got, tt.want)
			}
		})
	}
	if fi, err := os.Stat(filepath.Join(home, "sessions.json")); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("sessions.json: %v, %v", fi, err)
	}
}

// TestEvents 按项目订阅: 凭序号补发, 与实时事件重叠的序号只推送一次.
func TestEvents(t *testing.T) {
	home := isolate(t)
	root := newRepo(t)
	backlog := []*pairv1.Event{{Seq: 1}, {Seq: 2}, {Seq: 3}}
	tests := []struct {
		name   string
		query  string
		header string
		want   []string
	}{
		{"从头补发", "", "", []string{"1", "2", "3", "4"}},
		{"Last-Event-ID", "", "1", []string{"2", "3", "4"}},
		{"since 参数", "&since=2", "", []string{"3", "4"}},
		{"请求头优先", "&since=0", "3", []string{"4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 实时事件与补发重叠的序号 3 只推送一次; 通道关闭后响应结束.
			stub := newStub()
			stub.backlog, stub.live = backlog, make(chan *pairv1.Event, 2)
			stub.live <- &pairv1.Event{Seq: 3}
			stub.live <- &pairv1.Event{Seq: 4, Type: "doc_changed"}
			close(stub.live)
			s := serve(t, home, func() Service { return stub })
			req, err := http.NewRequest(http.MethodGet, "http://pair"+EventsPath+"?project="+s.open(t, root)+tt.query, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.header != "" {
				req.Header.Set("Last-Event-ID", tt.header)
			}
			res, err := s.unix.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, m := range regexp.MustCompile(`(?m)^id: (\d+)\ndata: \{.*\}\n\n`).FindAllStringSubmatch(string(body), -1) {
				ids = append(ids, m[1])
			}
			if !slices.Equal(ids, tt.want) {
				t.Errorf("推送序号 = %v, 期望 %v\n%s", ids, tt.want, body)
			}
			// 释放工作树锁, 下一个用例的常驻进程才能打开同一个项目.
			s.hub.close()
		})
	}
	s := serve(t, home, func() Service { return newStub() })
	if res, err := s.unix.Get("http://pair" + EventsPath + "?project=missing"); err != nil || res.StatusCode != http.StatusNotFound {
		t.Errorf("未登记的项目: %v, %v", res, err)
	}
}

// TestEventsAll 不带 project 的订阅收到全部项目与项目登记的实时事件, 各项目序号互相独立, 不带 id.
func TestEventsAll(t *testing.T) {
	home := isolate(t)
	stubs := map[string]*stubService{}
	var opening string
	s := serve(t, home, func() Service {
		stubs[opening] = newStub()
		return stubs[opening]
	})
	res, err := s.unix.Get("http://pair" + EventsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	next := func() *pairv1.Event {
		t.Helper()
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), "id:") {
				t.Fatalf("全局事件流不应带序号: %s", lines.Text())
			}
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				ev := new(pairv1.Event)
				if err := protojson.Unmarshal([]byte(data), ev); err != nil {
					t.Fatal(err)
				}
				return ev
			}
		}
		t.Fatalf("事件流已断开: %v", lines.Err())
		return nil
	}
	var ids, roots []string
	for _, name := range []string{"a", "b"} {
		opening = name
		roots = append(roots, newRepo(t))
		ids = append(ids, s.open(t, roots[len(roots)-1]))
		if ev := next(); ev.Type != EvProjectsChanged || ev.Project != "" {
			t.Fatalf("登记项目后的事件 = %v", ev)
		}
	}
	// 两个项目各自的 1 号事件都送达.
	for i, name := range []string{"a", "b"} {
		stubs[name].fan <- &pairv1.Event{Seq: 1, Type: "request_changed", Project: ids[i], Ids: []string{"r-1"}}
		if ev := next(); ev.Seq != 1 || ev.Project != ids[i] {
			t.Fatalf("项目 %s 的事件 = %v", name, ev)
		}
	}
	// 项目目录消失后, 下一次访问发现它无法打开并通知订阅方刷新项目列表.
	// Windows 无法删除仍被常驻进程持有工作树锁的目录.
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.RemoveAll(roots[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.ListProjects(context.Background(), &pairv1.ListProjectsRequest{}); err != nil {
		t.Fatal(err)
	}
	if ev := next(); ev.Type != EvProjectsChanged {
		t.Fatalf("项目无法打开后的事件 = %v", ev)
	}
}

// TestProjects 覆盖项目登记: 按需登记与持久化、无法打开的项目、工作树锁与移除.
func TestProjects(t *testing.T) {
	home := isolate(t)
	ctx := context.Background()
	stub := newStub()
	s := serve(t, home, func() Service { return stub })
	root := newRepo(t)
	id := s.open(t, root)

	plain := t.TempDir()
	bare := t.TempDir()
	git(t, bare, "init", "-q", "-b", "main")
	for _, tt := range []struct {
		name, dir string
		code      connect.Code
		message   string
	}{
		{"相对路径", "repo", connect.CodeInvalidArgument, "必须是绝对路径"},
		{"不在工作树中", plain, connect.CodeFailedPrecondition, "不在 Git 工作树中"},
		{"尚未初始化", bare, connect.CodeFailedPrecondition, "尚未初始化 Pairwise"},
	} {
		_, err := s.hub.OpenProject(ctx, &pairv1.OpenProjectRequest{Dir: tt.dir})
		if connect.CodeOf(err) != tt.code || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
	// 重复打开不重复登记, 无法打开的工作树不登记.
	s.open(t, root)
	list, err := s.hub.ListProjects(ctx, &pairv1.ListProjectsRequest{})
	if err != nil || len(list.Projects) != 1 || list.Projects[0].Id != id || list.Projects[0].Error != "" {
		t.Fatalf("项目列表 = %v, %v", list, err)
	}

	// 另一个 home 的常驻进程不能同时托管同一个工作树; 登记本身跨重启保留.
	other := serve(t, t.TempDir(), func() Service { return newStub() })
	if _, err := other.hub.OpenProject(ctx, &pairv1.OpenProjectRequest{Dir: root}); err == nil || !strings.Contains(err.Error(), "正由另一个常驻进程托管") {
		t.Errorf("工作树锁: %v", err)
	}
	s.hub.close()
	restarted := serve(t, home, func() Service { return stub })
	if list, err := restarted.hub.ListProjects(ctx, &pairv1.ListProjectsRequest{}); err != nil || len(list.Projects) != 1 || list.Projects[0].Root != root {
		t.Fatalf("重启后的项目列表 = %v, %v", list, err)
	}

	// 还有等待回应的请求时拒绝移除.
	stub.pending = []*pairv1.Interaction{{Id: "r-1"}}
	if _, err := restarted.hub.RemoveProject(ctx, &pairv1.RemoveProjectRequest{Id: id}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("有等待中的请求时移除: %v", err)
	}
	// 工作树被删除后项目带原因列出, 请求被拒绝, 仍可移除.
	// Windows 不允许删除被打开的文件, 常驻进程持有工作树锁期间无法删除工作树, 只验证移除.
	stub.pending = nil
	if runtime.GOOS != "windows" {
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		list, err = restarted.hub.ListProjects(ctx, &pairv1.ListProjectsRequest{})
		if err != nil || len(list.Projects) != 1 || !strings.Contains(list.Projects[0].Error, "已不存在") {
			t.Fatalf("工作树删除后的项目列表 = %v, %v", list, err)
		}
		if _, err := restarted.hub.ListDocs(ctx, &pairv1.ListDocsRequest{Project: id}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("工作树删除后的请求: %v", err)
		}
	}
	if _, err := restarted.hub.RemoveProject(ctx, &pairv1.RemoveProjectRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	if list, _ := restarted.hub.ListProjects(ctx, &pairv1.ListProjectsRequest{}); len(list.Projects) != 0 {
		t.Errorf("移除后的项目列表 = %v", list)
	}
}

func TestListDirs(t *testing.T) {
	isolate(t)
	s := serve(t, t.TempDir(), nil)
	parent := t.TempDir()
	for _, d := range []string{"Alpha/.pair", "alps", "beta", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(parent, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "alfile"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// ~ 与空前缀都指主目录.
	t.Setenv("HOME", parent)
	t.Setenv("USERPROFILE", parent)
	sep := string(filepath.Separator)
	for _, tt := range []struct{ prefix, want string }{
		{parent + sep, "Alpha* alps beta"},
		{"", "Alpha* alps beta"},
		{"~/al", "Alpha* alps"},
		{filepath.Join(parent, "al"), "Alpha* alps"},
		{parent + sep + ".", ".hidden"},
		{filepath.Join(parent, "missing") + sep, ""},
	} {
		res, err := s.hub.ListDirs(context.Background(), &pairv1.ListDirsRequest{Prefix: tt.prefix})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range res.Dirs {
			name := d.Name
			if d.Initialized {
				name += "*"
			}
			got = append(got, name)
		}
		if strings.Join(got, " ") != tt.want {
			t.Errorf("ListDirs(%q) = %v, 期望 %s", tt.prefix, got, tt.want)
		}
	}
	if _, err := s.hub.ListDirs(context.Background(), &pairv1.ListDirsRequest{Prefix: "relative"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("相对路径: %v", err)
	}
}

// TestKeepErrorMessage 验证普通错误的原因传到 CLI, 而不是被 Connect 抹成 "unknown".
func TestKeepErrorMessage(t *testing.T) {
	home := isolate(t)
	s := serve(t, home, func() Service { return newStub() })
	id := s.open(t, newRepo(t))
	c := pairv1connect.NewPairServiceClient(connect.NewClient(connecthttp.NewTransport(s.unix, "http://pair")))
	_, err := c.Status(context.Background(), &pairv1.StatusRequest{Project: id})
	if connect.CodeOf(err) != connect.CodeInternal || !strings.Contains(err.Error(), "常驻进程内部错误：磁盘已满") {
		t.Fatalf("err = %v", err)
	}
	if _, err := c.Check(context.Background(), &pairv1.CheckRequest{Project: id}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("业务错误码被改写: %v", err)
	}
	if _, err := c.Status(context.Background(), &pairv1.StatusRequest{Project: "missing"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("未登记的项目: %v", err)
	}
}

// TestUIFrameSrc 确认工作台页面禁止子框架加载任何地址: 草图的 iframe 只能是 srcdoc, 草图导航到别处时被拦截.
func TestUIFrameSrc(t *testing.T) {
	fsys := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	for _, p := range []string{"/", "/index.html", "/#/p/x"} {
		rec := httptest.NewRecorder()
		ui(fsys)(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if got := rec.Header().Get("Content-Security-Policy"); got != "frame-src 'none'" {
			t.Errorf("%s: Content-Security-Policy = %q", p, got)
		}
	}
}
