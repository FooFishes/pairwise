package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

// serve 在 home 上以默认配置 (监听回环地址, 不认证) 启动处理逻辑, 每次打开项目时由 next 提供业务实现.
func serve(t *testing.T, home string, next func() Service) *server {
	t.Helper()
	return serveWith(t, home, Config{Host: "127.0.0.1"}, next)
}

// serveWith 按 cfg 启动处理逻辑. 初始监听始终在 127.0.0.1 上, cfg.Host 只决定校验规则; 经 UpdateSettings 修改地址时真实地重新监听.
func serveWith(t *testing.T, home string, cfg Config, next func() Service) *server {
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
	acc, err := newAccess(home, cfg, tcp)
	if err != nil {
		t.Fatal(err)
	}
	h, err := newHub(context.Background(), home, acc, time.Now(), func(context.Context, string) (Service, error) { return next(), nil })
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: newHandler(h, acc)}
	go func() { _ = acc.serve(srv) }()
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

// url 经 Unix Socket 获取工作台地址.
func (s *server) url(t *testing.T) (u struct {
	URL  string
	Auth bool
}) {
	t.Helper()
	res, err := s.unix.Post("http://pair"+URLPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&u); err != nil {
		t.Fatal(err)
	}
	return u
}

// login 以一次性令牌换取会话 Cookie.
func (s *server) login(t *testing.T) (tokenURL string, session *http.Cookie) {
	t.Helper()
	token := s.url(t)
	if !token.Auth || !strings.HasPrefix(token.URL, s.base+"/?token=") {
		t.Fatalf("令牌地址 = %+v", token)
	}
	res := do(t, browser, http.MethodGet, token.URL, "", "", nil)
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

// TestGuard 默认不认证: 地址固定, 只校验 Host 与 Origin.
func TestGuard(t *testing.T) {
	home := isolate(t)
	s := serve(t, home, nil)
	port := strings.TrimPrefix(s.base, "http://127.0.0.1:")
	ping := s.base + pairv1connect.DaemonServicePingProcedure
	if u := s.url(t); u.Auth || u.URL != s.base+"/" {
		t.Fatalf("工作台地址 = %+v", u)
	}
	tests := []struct {
		name         string
		host, origin string
		want         int
	}{
		{"无 Cookie", "", "", http.StatusOK},
		{"localhost 同源", "localhost:" + port, "http://localhost:" + port, http.StatusOK},
		{"127.0.0.1 同源", "", s.base, http.StatusOK},
		{"非本机 Host", "evil.example:" + port, "", http.StatusForbidden},
		{"其他端口 Host", "127.0.0.1:1", "", http.StatusForbidden},
		{"跨站 Origin", "", "http://evil.example", http.StatusForbidden},
		{"Origin 与 Host 不同源", "", "http://localhost:" + port, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := do(t, browser, http.MethodPost, ping, tt.host, tt.origin, nil).StatusCode; got != tt.want {
				t.Errorf("状态码 = %d, 期望 %d", got, tt.want)
			}
		})
	}
	if got := do(t, browser, http.MethodPost, s.base+URLPath, "", "", nil).StatusCode; got != http.StatusNotFound {
		t.Errorf("TCP 侧获取地址: 状态码 = %d, 期望 404", got)
	}
	if _, err := os.Stat(filepath.Join(home, "sessions.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("不认证时不应写入 sessions.json: %v", err)
	}
}

// TestGuardAuth 开启认证: 一次性令牌换取会话 Cookie, 会话落盘. 监听非回环地址时 Host 不受限, 由会话把关.
func TestGuardAuth(t *testing.T) {
	home := isolate(t)
	s := serveWith(t, home, Config{Host: "127.0.0.1", Auth: true}, nil)
	port := strings.TrimPrefix(s.base, "http://127.0.0.1:")
	ping := s.base + pairv1connect.DaemonServicePingProcedure
	tokenURL, session := s.login(t)

	// 会话落盘: 常驻进程重启后已打开的工作台继续可用.
	restarted := serveWith(t, home, Config{Host: "127.0.0.1", Auth: true}, nil)
	restartedPing := restarted.base + pairv1connect.DaemonServicePingProcedure
	sameSession := &http.Cookie{Name: "pair_session_" + strings.TrimPrefix(restarted.base, "http://127.0.0.1:"), Value: session.Value}

	// 监听非回环地址: 强制认证, 任意 Host 均可凭会话访问.
	remote := serveWith(t, home, Config{Host: "0.0.0.0"}, nil)
	remotePing := remote.base + pairv1connect.DaemonServicePingProcedure
	remotePort := strings.TrimPrefix(remote.base, "http://127.0.0.1:")
	if !remote.url(t).Auth {
		t.Fatal("监听非回环地址时应强制认证")
	}
	_, remoteSession := remote.login(t)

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
		{"跨站 Origin", browser, http.MethodPost, ping, "", "http://evil.example", session, http.StatusForbidden},
		{"TCP 侧不能申请令牌", browser, http.MethodPost, s.base + URLPath, "", "", session, http.StatusNotFound},
		{"非回环: 主机名访问", browser, http.MethodPost, remotePing, "pair.lan:" + remotePort, "https://pair.lan:" + remotePort, remoteSession, http.StatusOK},
		{"非回环: 无 Cookie", browser, http.MethodPost, remotePing, "pair.lan:" + remotePort, "", nil, http.StatusUnauthorized},
		{"非回环: 跨站 Origin", browser, http.MethodPost, remotePing, "pair.lan:" + remotePort, "http://evil.example", remoteSession, http.StatusForbidden},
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

// TestSettings 在工作台中修改访问设置: 立即生效并写回配置, 发起修改的浏览器不失去访问; 无法监听的地址被拒绝且不改动任何状态.
func TestSettings(t *testing.T) {
	home := isolate(t)
	s := serve(t, home, nil)
	ping := s.base + pairv1connect.DaemonServicePingProcedure
	update := func(body string, cookie *http.Cookie) (*http.Response, string) {
		t.Helper()
		return updateSettings(t, s.base, "", body, cookie)
	}
	config := func() Config {
		t.Helper()
		c, err := LoadConfig(home)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	// 开启认证: 响应签发会话, 之后没有会话的请求被拒绝.
	res, body := update(`{"host":"127.0.0.1","auth":true}`, nil)
	if res.StatusCode != http.StatusOK || strings.Contains(body, "redirect") || len(res.Cookies()) != 1 {
		t.Fatalf("开启认证: %s %s, Cookie %v", res.Status, body, res.Cookies())
	}
	session := res.Cookies()[0]
	if got := do(t, browser, http.MethodPost, ping, "", "", nil).StatusCode; got != http.StatusUnauthorized {
		t.Errorf("开启认证后无会话: 状态码 = %d", got)
	}
	if got := do(t, browser, http.MethodPost, ping, "", "", session).StatusCode; got != http.StatusOK {
		t.Errorf("开启认证后凭签发的会话: 状态码 = %d", got)
	}
	if c := config(); c != (Config{Host: "127.0.0.1", Auth: true}) {
		t.Errorf("配置 = %+v", c)
	}

	// 无法监听的地址: 报错, 原监听与配置不变.
	if res, body := update(`{"host":"192.0.2.1","auth":true}`, session); res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "修复操作") {
		t.Errorf("无法监听的地址: %s %s", res.Status, body)
	}
	if got := do(t, browser, http.MethodPost, ping, "", "", session).StatusCode; got != http.StatusOK {
		t.Errorf("恢复原监听后: 状态码 = %d", got)
	}
	if c := config(); c.Host != "127.0.0.1" {
		t.Errorf("失败后配置被改动: %+v", c)
	}

	// 恢复默认: 不再认证.
	if res, body := update(`{}`, session); res.StatusCode != http.StatusOK {
		t.Fatalf("恢复默认: %s %s", res.Status, body)
	}
	if got := do(t, browser, http.MethodPost, ping, "", "", nil).StatusCode; got != http.StatusOK {
		t.Errorf("恢复默认后: 状态码 = %d", got)
	}
	if c := config(); c != (Config{Host: "127.0.0.1"}) {
		t.Errorf("配置 = %+v", c)
	}
	if _, err := s.hub.IssueLogin(context.Background(), &pairv1.IssueLoginRequest{}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("未认证时签发令牌: %v", err)
	}
}

// updateSettings 像浏览器一样经 TCP 调用 UpdateSettings; host 非空时作为请求的 Host, 同源的 Origin 随之改变.
func updateSettings(t *testing.T, base, host, body string, cookie *http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+pairv1connect.DaemonServiceUpdateSettingsProcedure, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	if host != "" {
		req.Host = host
		req.Header.Set("Origin", "http://"+host)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// TestSettingsRedirect 经局域网地址打开的工作台把监听改为仅本机: 原地址不再可达, 响应给出带一次性令牌的新地址.
// 只改认证、不改地址时不跳转.
func TestSettingsRedirect(t *testing.T) {
	home := isolate(t)
	s := serveWith(t, home, Config{Host: "0.0.0.0"}, nil)
	port := strings.TrimPrefix(s.base, "http://127.0.0.1:")
	lan := "10.1.2.3:" + port
	_, session := s.login(t)

	if res, body := updateSettings(t, s.base, lan, `{"host":"0.0.0.0","auth":true}`, session); res.StatusCode != http.StatusOK || strings.Contains(body, "redirect") {
		t.Fatalf("地址不变: %s %s", res.Status, body)
	}
	res, body := updateSettings(t, s.base, lan, `{"host":"127.0.0.1","auth":true}`, session)
	var got struct{ Redirect string }
	if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != http.StatusOK || len(res.Cookies()) != 0 {
		t.Fatalf("改为仅本机: %s %s", res.Status, body)
	}
	if !strings.HasPrefix(got.Redirect, s.base+"/?token=") {
		t.Fatalf("redirect = %q", got.Redirect)
	}
	if res := do(t, browser, http.MethodGet, got.Redirect, "", "", nil); res.StatusCode != http.StatusFound || len(res.Cookies()) != 1 {
		t.Errorf("新地址的令牌: %s", res.Status)
	}
	// 改为仅本机后, 经局域网地址的已有连接按新规则被拒绝.
	if got := do(t, browser, http.MethodPost, s.base+pairv1connect.DaemonServicePingProcedure, lan, "", session).StatusCode; got != http.StatusForbidden {
		t.Errorf("局域网 Host: 状态码 = %d", got)
	}
}
