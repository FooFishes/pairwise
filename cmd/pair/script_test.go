package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rogpeppe/go-internal/testscript"

	"github.com/FooFishes/pairwise/internal/cli"
	"github.com/FooFishes/pairwise/internal/core"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"pair":    func() { os.Exit(cli.Execute(core.New)) },
		"mcpcall": func() { os.Exit(mcpCall(os.Args[1:])) },
	})
}

// TestScript 在临时创建的真实 Git 仓库中执行 testdata/script 下的完整 CLI 流程.
func TestScript(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir: filepath.Join("..", "..", "testdata", "script"),
		Setup: func(env *testscript.Env) error {
			// Socket 路径受系统长度上限约束, 不能放在很深的 $WORK 下.
			runtime, err := os.MkdirTemp("", "pair")
			if err != nil {
				return err
			}
			env.Setenv("PAIR_RUNTIME_DIR", runtime)
			// 每个用例一个常驻进程: 用户级目录各自独立, 工作台端口随机, 并行执行互不干扰.
			env.Setenv("PAIR_HOME", filepath.Join(runtime, "home"))
			env.Setenv("PAIR_PORT", "0")
			env.Setenv("PAIR_NO_NOTIFY", "1")
			// 供用例复制出构建指纹不同的另一份可执行文件.
			exe, err := exec.LookPath("pair")
			if err != nil {
				return err
			}
			env.Setenv("PAIR_EXE", exe)
			env.Setenv("HOME", env.WorkDir)
			env.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			// 关闭提交后在后台运行的 git maintenance, 它会与临时目录的清理竞争.
			env.Setenv("GIT_CONFIG_COUNT", "1")
			env.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
			env.Setenv("GIT_CONFIG_VALUE_0", "false")
			env.Setenv("GIT_AUTHOR_NAME", "pair")
			env.Setenv("GIT_AUTHOR_EMAIL", "pair@example.com")
			env.Setenv("GIT_COMMITTER_NAME", "pair")
			env.Setenv("GIT_COMMITTER_EMAIL", "pair@example.com")
			env.Defer(func() {
				// 每个用例结束时停止它拉起的常驻进程.
				stop := exec.Command("pair", "serve", "--stop")
				stop.Dir = env.WorkDir
				stop.Env = env.Vars
				_ = stop.Run()
				_ = os.RemoveAll(runtime)
			})
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode": cmdExitCode,
			"expand":   cmdExpand,
			"grab":     cmdGrab,
			"http":     cmdHTTP,
			"poll":     cmdPoll,
			"sleep":    cmdSleep,
		},
	})
}

// cmdExitCode 实现 `exitcode CODE PROGRAM [ARGS...]`: 执行程序并要求退出码恰为 CODE.
// 宿主把 Hook 的退出码 2 视为阻塞, `! pair hook` 无法区分它与 1.
func cmdExitCode(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("usage: exitcode CODE PROGRAM [ARGS...]")
	}
	want, err := strconv.Atoi(args[0])
	ts.Check(err)
	code := 0
	var exit *exec.ExitError
	if err := ts.Exec(args[1], args[2:]...); errors.As(err, &exit) {
		code = exit.ExitCode()
	} else {
		ts.Check(err)
	}
	if code != want {
		ts.Fatalf("%s 的退出码为 %d, 期望 %d", strings.Join(args[1:], " "), code, want)
	}
}

// cmdExpand 实现 `expand FILE...`: 原地把 JSON 文件中的 $NAME 展开为按 JSON 字符串转义的环境变量值.
// 宿主 Hook 输入中的 cwd 与 file_path 是绝对路径, 归档中的 JSON 须在运行时代入 $WORK (Windows 上含反斜杠).
func cmdExpand(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) == 0 {
		ts.Fatalf("usage: expand FILE...")
	}
	escape := func(name string) string {
		b, err := json.Marshal(ts.Getenv(name))
		ts.Check(err)
		return string(b[1 : len(b)-1])
	}
	for _, f := range args {
		ts.Check(os.WriteFile(ts.MkAbs(f), []byte(os.Expand(ts.ReadFile(f), escape)), 0o644))
	}
}

// cmdGrab 实现 `grab NAME REGEXP FILE`: 把 FILE (可以是 stdout 或 stderr) 中 REGEXP 首个分组的
// 首次匹配存入环境变量 NAME, 供后续命令以 $NAME 引用 (如 base 哈希、端口与令牌).
func cmdGrab(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 3 {
		ts.Fatalf("usage: grab NAME REGEXP FILE")
	}
	m := regexp.MustCompile(args[1]).FindStringSubmatch(ts.ReadFile(args[2]))
	if len(m) < 2 {
		ts.Fatalf("%s 中没有匹配 %q 的内容", args[2], args[1])
	}
	ts.Setenv(args[0], m[1])
}

// cmdHTTP 实现 `http [-H 'Name: value']... METHOD URL [BODY]`: 不跟随重定向地发出请求,
// 向 stdout 输出 `status <code>`、Location 与 Set-Cookie 响应头以及响应体. `-H 'Host: x'` 改写 Host.
// BODY 为 `@FILE` 时读取文件作为请求体, 含绝对路径的 JSON 须先经 expand 转义 (Windows 上含反斜杠).
func cmdHTTP(ts *testscript.TestScript, neg bool, args []string) {
	var headers []string
	for len(args) >= 2 && args[0] == "-H" {
		headers, args = append(headers, args[1]), args[2:]
	}
	if len(args) != 2 && len(args) != 3 {
		ts.Fatalf("usage: http [-H 'Name: value']... METHOD URL [BODY]")
	}
	var body io.Reader
	if len(args) == 3 {
		s := args[2]
		if f, ok := strings.CutPrefix(s, "@"); ok {
			s = ts.ReadFile(f)
		}
		body = strings.NewReader(s)
	}
	req, err := http.NewRequest(args[0], args[1], body)
	ts.Check(err)
	for _, h := range headers {
		k, v, _ := strings.Cut(h, ":")
		if v = strings.TrimSpace(v); strings.EqualFold(k, "Host") {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	c := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	ts.Check(err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	ts.Check(err)
	fmt.Fprintf(ts.Stdout(), "status %d\n", res.StatusCode)
	for _, k := range []string{"Location", "Set-Cookie"} {
		for _, v := range res.Header.Values(k) {
			fmt.Fprintf(ts.Stdout(), "%s: %s\n", k, v)
		}
	}
	fmt.Fprintf(ts.Stdout(), "\n%s", b)
	if ok := res.StatusCode < 400; ok == neg {
		ts.Fatalf("unexpected status %s", res.Status)
	}
}

// cmdPoll 实现 `poll REGEXP PROGRAM [ARGS...]`: 每 50ms 执行一次程序, 直到其 stdout 匹配 REGEXP,
// 10 秒内仍不匹配则失败. 用于等待常驻进程经文件监听感知分支切换或外部改动.
func cmdPoll(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("usage: poll REGEXP PROGRAM [ARGS...]")
	}
	re := regexp.MustCompile(args[0])
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if ts.Exec(args[1], args[2:]...) == nil && re.MatchString(ts.ReadFile("stdout")) {
			return
		}
		if time.Now().After(deadline) {
			ts.Fatalf("10 秒内 %s 的输出仍不匹配 %q", strings.Join(args[1:], " "), args[0])
		}
	}
}

// cmdSleep 实现 `sleep DURATION`, 用于等待后台命令或文件监听生效.
func cmdSleep(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("usage: sleep DURATION")
	}
	d, err := time.ParseDuration(args[0])
	ts.Check(err)
	time.Sleep(d)
}

// mcpCall 实现程序 `mcpcall TOOL [KEY=VALUE | KEY=@FILE | KEY:=JSON]...`: 以子进程启动 `pair mcp`,
// 经真实的 stdio MCP 连接调用一次工具. 文本内容写到 stdout; 工具返回错误时把错误文本写到 stderr 并以 1 退出,
// 结果附带 structuredContent 时同样以 1 退出 (宿主有它时只把 JSON 交给模型). TOOL 为 tools/list 时逐行输出工具名.
// 收到 SIGINT 时取消调用, 客户端随之发送 notifications/cancelled. 环境变量 MCPCALL_PAIR 指定启动 pair mcp 的
// 可执行文件, 默认取 PATH 中的 pair.
func mcpCall(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: mcpcall TOOL [KEY=VALUE | KEY=@FILE | KEY:=JSON]...")
		return 2
	}
	params := map[string]any{}
	for _, kv := range args[1:] {
		if k, v, ok := strings.Cut(kv, ":="); ok {
			params[k] = json.RawMessage(v)
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		if f, ok := strings.CutPrefix(v, "@"); ok {
			b, err := os.ReadFile(f)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			v = string(b)
		}
		params[k] = v
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c := mcp.NewClient(&mcp.Implementation{Name: "pairtest", Version: "0"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.CommandTransport{Command: exec.Command(cmp.Or(os.Getenv("MCPCALL_PAIR"), "pair"), "mcp")}, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer cs.Close()
	if args[0] == "tools/list" {
		res, err := cs.ListTools(ctx, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		for _, t := range res.Tools {
			fmt.Println(t.Name)
		}
		return 0
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: args[0], Arguments: params})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, ct := range res.Content {
		if t, ok := ct.(*mcp.TextContent); ok {
			if res.IsError {
				fmt.Fprintln(os.Stderr, t.Text)
			} else {
				fmt.Print(t.Text)
			}
		}
	}
	if res.IsError {
		return 1
	}
	if res.StructuredContent != nil {
		fmt.Fprintln(os.Stderr, "工具结果不应附带 structuredContent")
		return 1
	}
	return 0
}
