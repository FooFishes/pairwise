package daemon

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/gen/pair/v1/pairv1connect"
)

// isolate 隔离用户与系统级 git 配置, 并把常驻进程的用户级目录与运行目录指向临时目录, 返回用户级目录.
func isolate(t *testing.T) string {
	t.Helper()
	// Socket 路径受系统长度上限约束, 不用很深的 t.TempDir().
	runtime, err := os.MkdirTemp("", "pair")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtime) })
	home := t.TempDir()
	for k, v := range map[string]string{
		"PAIR_RUNTIME_DIR":    runtime,
		HomeEnv:               home,
		PortEnv:               "0",
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		// 关闭提交后在后台运行的 git maintenance, 它会与临时目录的清理竞争.
		"GIT_CONFIG_COUNT":   "1",
		"GIT_CONFIG_KEY_0":   "maintenance.auto",
		"GIT_CONFIG_VALUE_0": "false",
	} {
		t.Setenv(k, v)
	}
	return home
}

// newRepo 创建已初始化 Pairwise 的真实 Git 仓库, 返回解析过符号链接的工作树根目录.
func newRepo(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(root, ".pair", "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func expect(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("未收到%s通知", what)
	}
}

// TestRun 以 stubService 作为项目的业务实现运行常驻进程: 单实例、打开项目后的文件监听与退出时的清理.
func TestRun(t *testing.T) {
	home := isolate(t)
	root := newRepo(t)
	svc := newStub()
	ctx := context.Background()
	ran := make(chan error, 1)
	go func() {
		ran <- Run(ctx, func(context.Context, string) (Service, error) { return svc, nil })
	}()
	var info *Info
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var err error
		if info, err = ReadInfo(home); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("常驻进程未写出 daemon.json")
		}
	}
	// Windows 上访问控制交给 ACL, 目录没有权限位.
	if fi, err := os.Stat(filepath.Dir(info.Socket)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Fatalf("socket 目录 %s: %v, %v", filepath.Dir(info.Socket), fi, err)
	}
	if err := Run(ctx, nil); err == nil || err.Error() != "常驻进程已在运行" {
		t.Fatalf("第二个实例: %v", err)
	}

	// 项目不随进程启动绑定, 打开后才开始监听它的 .pair/ 与 HEAD.
	unix := unixClient(info.Socket)
	daemon := pairv1connect.NewDaemonServiceClient(connect.NewClient(connecthttp.NewTransport(unix, "http://pair")))
	opened, err := daemon.OpenProject(ctx, &pairv1.OpenProjectRequest{Dir: filepath.Join(root, ".pair")})
	if err != nil {
		t.Fatal(err)
	}
	if p := opened.Project; p.Id != ProjectID(root) || p.Root != root || p.Name != filepath.Base(root) {
		t.Fatalf("项目 = %v", p)
	}

	pairDir := filepath.Join(root, ".pair")
	write := func(rel string) func() error {
		return func() error { return os.WriteFile(filepath.Join(pairDir, rel), []byte("# x\n"), 0o644) }
	}
	steps := []struct {
		what   string
		ch     chan struct{}
		change func() error
	}{
		{"文件变化", svc.reloaded, write("modules/a.md")},
		{"新建目录", svc.reloaded, func() error { return os.MkdirAll(filepath.Join(pairDir, "flows", "nested"), 0o755) }},
		{"新目录中的文件变化", svc.reloaded, write("flows/nested/b.md")},
		{"删除 .pair/", svc.reloaded, func() error { return os.RemoveAll(pairDir) }},
		{"重建 .pair/", svc.reloaded, func() error { return os.Mkdir(pairDir, 0o755) }},
		{"重建后的文件变化", svc.reloaded, write("c.md")},
		{"分支切换", svc.branched, func() error {
			return exec.Command("git", "-C", root, "checkout", "-q", "-b", "feature").Run()
		}},
	}
	for _, st := range steps {
		// 排空上一步的后续通知, 收到的通知只能来自本步改动.
		time.Sleep(3 * debounce)
		for len(st.ch) > 0 {
			<-st.ch
		}
		if err := st.change(); err != nil {
			t.Fatal(err)
		}
		expect(t, st.ch, st.what)
	}

	// 有 SSE 连接未断开时也能及时退出.
	res, err := unix.Get("http://pair" + EventsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := daemon.Shutdown(ctx, &pairv1.ShutdownRequest{}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ran:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("有 SSE 连接时未能及时退出")
	}
	for _, p := range []string{info.Socket, InfoPath(home)} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("退出后 %s 仍存在: %v", p, err)
		}
	}
	if !svc.closed.Load() {
		t.Error("退出时未关闭项目的业务实现")
	}
}
