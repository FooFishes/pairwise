// Package cli 定义 pair 命令行. 默认文本输出面向模型阅读: 成功时附带下一步提示,
// 失败时给出原因与可直接执行的修复命令; --json 输出结构化结果.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"

	"connectrpc.com/connect/v2"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/FooFishes/pairwise/internal/client"
	"github.com/FooFishes/pairwise/internal/daemon"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Execute 运行命令行并返回退出码. newService 用于隐藏子命令 pair daemon 启动常驻进程,
// 由 main 注入以免 cli 依赖 core.
func Execute(newService daemon.NewService) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, newService, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// run 执行一次命令. 退出码: 成功 0, 业务错误与检查未通过 1, 用法错误 2.
func run(ctx context.Context, newService daemon.NewService, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRoot(newService)
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}
	if code, ok := errors.AsType[exitCode](err); ok {
		return int(code)
	}
	// 执行阶段的业务错误都已被 wrapRun 转成 exitCode, 其余错误来自参数解析与校验.
	fmt.Fprintf(stderr, "用法错误：%s\n用法：%s\n执行 `%s --help` 查看完整说明\n", localize(err.Error()), cmd.UseLine(), cmd.CommandPath())
	return 2
}

// cobraErrors 把 cobra 与 pflag 常见的英文用法错误改写为中文.
var cobraErrors = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`^accepts (\d+) arg\(s\), received (\d+)`), "需要 $1 个参数，实际传入 $2 个"},
	{regexp.MustCompile(`^requires at least (\d+) arg\(s\), only received (\d+)`), "至少需要 $1 个参数，实际传入 $2 个"},
	{regexp.MustCompile(`^accepts at most (\d+) arg\(s\), received (\d+)`), "最多接受 $1 个参数，实际传入 $2 个"},
	{regexp.MustCompile(`^accepts between (\d+) and (\d+) arg\(s\), received (\d+)`), "需要 $1 到 $2 个参数，实际传入 $3 个"},
	{regexp.MustCompile(`^unknown command (".*?") for ".*?"`), "未知命令 $1"},
	{regexp.MustCompile(`\n\nDid you mean this\?\n`), "\n是否想执行：\n"},
	{regexp.MustCompile(`^required flag\(s\) (.*) not set`), "缺少必填参数 $1"},
	{regexp.MustCompile(`^unknown flag: (\S+)`), "未知参数 $1"},
	{regexp.MustCompile(`^unknown shorthand flag: '(.)' in (\S+)`), "未知参数 -$1（位于 $2）"},
	{regexp.MustCompile(`^flag needs an argument: (.*)`), "参数 $1 需要取值"},
	{regexp.MustCompile(`^invalid argument (".*?") for (".*?") flag: .*`), "参数 $2 的取值 $1 无效"},
	{regexp.MustCompile(`^invalid argument (".*?") for ".*?"`), "参数 $1 无效"},
	{regexp.MustCompile(`^if any flags in the group \[(\S+) (\S+)\] are set none of the others can be.*`), "--$1 与 --$2 不能同时使用"},
}

func localize(msg string) string {
	for _, c := range cobraErrors {
		msg = c.re.ReplaceAllString(msg, c.repl)
	}
	return msg
}

// app 持有全局参数.
type app struct {
	newService daemon.NewService
	json       bool
	session    string
}

func newRoot(newService daemon.NewService) *cobra.Command {
	a := &app{newService: newService}
	root := &cobra.Command{
		Use:           "pair",
		Short:         "Pairwise：开发者与 Coding Agent 的可视化产品文档协作工具",
		Version:       daemon.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate("{{.Version}}\n")
	// 两个参数对全部命令生效; --session 是 ask、review 请求与 update、delete 写入上的会话标签.
	pf := root.PersistentFlags()
	pf.BoolVar(&a.json, "json", false, "以 JSON 格式输出响应")
	pf.StringVar(&a.session, "session", os.Getenv("PAIR_SESSION_ID"), "发起 ask、review、update 与 delete 的会话 ID（默认读取环境变量 PAIR_SESSION_ID）")
	root.AddCommand(
		a.initCmd(), a.checkCmd(), a.mergeDriverCmd(),
		a.serveCmd(), a.projectCmd(), a.statusCmd(), a.listCmd(), a.showCmd(), a.lookupCmd(),
		a.updateCmd(), a.deleteCmd(), a.exportCmd(), a.confirmCmd(), a.askCmd(), a.reviewCmd(), a.waitCmd(),
		a.mcpCmd(), a.watchCmd(), a.hookCmd(), a.daemonCmd(),
	)
	wrapRun(root)
	return root
}

// exitCode 是原因已输出、只需以该退出码结束的错误.
type exitCode int

func (c exitCode) Error() string {
	return "exit " + strconv.Itoa(int(c))
}

// usageError 是执行阶段才能发现的用法错误, 与参数解析错误一样以退出码 2 结束.
type usageError string

func (e usageError) Error() string {
	return string(e)
}

func usagef(format string, args ...any) error {
	return usageError(fmt.Sprintf(format, args...))
}

// wrapRun 让执行阶段的错误输出原因后以退出码 1 结束 (参数或输入不合法为 2).
func wrapRun(c *cobra.Command) {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			err := run(cmd, args)
			if err == nil || errors.As(err, new(exitCode)) || errors.As(err, new(usageError)) {
				return err
			}
			fmt.Fprintln(cmd.ErrOrStderr(), errMessage(err))
			// 常驻进程校验出的参数或输入不合法与 CLI 侧的用法错误同属一类.
			if connect.CodeOf(err) == connect.CodeInvalidArgument {
				return exitCode(2)
			}
			return exitCode(1)
		}
	}
	for _, sub := range c.Commands() {
		wrapRun(sub)
	}
}

// errMessage 返回面向用户的错误信息. 常驻进程生成的业务错误只取其 Message, 不带错误码前缀.
func errMessage(err error) string {
	if ce, ok := errors.AsType[*connect.Error](err); ok && ce.Message() != "" {
		return ce.Message()
	}
	return err.Error()
}

// reply 在 --json 时输出 msg 的 JSON, 否则输出 text.
func (a *app) reply(cmd *cobra.Command, msg proto.Message, text string) error {
	if a.json {
		return writeJSON(cmd.OutOrStdout(), msg, true)
	}
	_, err := io.WriteString(cmd.OutOrStdout(), text)
	return err
}

// writeObject 输出由若干字段组成的 JSON 对象, kv 依次为字段名与值, proto 消息按 protojson 编码.
func writeObject(w io.Writer, kv ...any) error {
	var b bytes.Buffer
	b.WriteByte('{')
	for i := 0; i+1 < len(kv); i += 2 {
		var v []byte
		var err error
		if m, ok := kv[i+1].(proto.Message); ok {
			v, err = protojson.Marshal(m)
		} else {
			v, err = json.Marshal(kv[i+1])
		}
		if err != nil {
			return err
		}
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:%s", kv[i], v)
	}
	b.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, b.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	_, err := out.WriteTo(w)
	return err
}

// writeJSON 输出 msg 的 protojson, indent 为假时输出单行. protojson 有意随机化空白,
// 经 encoding/json 规整后输出才稳定.
func writeJSON(w io.Writer, msg proto.Message, indent bool) error {
	b, err := protojson.Marshal(msg)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if indent {
		err = json.Indent(&out, b, "", "  ")
	} else {
		err = json.Compact(&out, b)
	}
	if err != nil {
		return err
	}
	out.WriteByte('\n')
	_, err = out.WriteTo(w)
	return err
}

// dial 连接常驻进程 (未运行时自动拉起) 并打开当前目录所在工作树的项目, 返回项目 ID.
// 工作树是否已初始化在本进程内先行判断, 未初始化时不拉起常驻进程.
func dial(cmd *cobra.Command) (*client.Client, string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, "", err
	}
	ctx := cmd.Context()
	r, err := repo.Open(ctx, dir)
	if err != nil {
		return nil, "", err
	}
	c, err := client.Dial(ctx)
	if err != nil {
		return nil, "", err
	}
	p, err := c.Project(ctx, r.Root())
	if err != nil {
		return nil, "", err
	}
	return c, p.Id, nil
}

// rpc 在当前项目上执行 call, 按 --json 或 text 输出响应.
func rpc[Res proto.Message](a *app, cmd *cobra.Command,
	call func(c *client.Client, ctx context.Context, project string) (Res, error), text func(Res) string) error {
	c, project, err := dial(cmd)
	if err != nil {
		return err
	}
	res, err := call(c, cmd.Context(), project)
	if err != nil {
		return err
	}
	return a.reply(cmd, res, text(res))
}

// readOptional 与 readInput 相同, 但允许没有输入: 只交回草图时文字保持不变.
// stdin 只在是普通文件 (heredoc) 或管道时读取; 终端与宿主保持打开的 socket 不读取, 否则会一直阻塞.
func readOptional(cmd *cobra.Command, file string) (string, error) {
	if file != "" {
		return readInput(cmd, file)
	}
	in := cmd.InOrStdin()
	if f, ok := in.(*os.File); ok {
		if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() && fi.Mode()&os.ModeNamedPipe == 0 {
			return "", nil
		}
	}
	b, err := io.ReadAll(in)
	if len(bytes.TrimSpace(b)) == 0 {
		return "", err
	}
	return string(b), err
}

// readInput 读取 --file 指定的文件; 未指定时读取 stdin. stdin 是终端、输入为空或只有空白时
// 一律按缺少输入的用法错误处理, 避免遗漏 heredoc 或生成了空文件时清空文档内容.
func readInput(cmd *cobra.Command, file string) (string, error) {
	const missing = "缺少输入内容：使用 `<<'EOF'` 通过 stdin 传入，或使用 `--file <doc.md>` 指定文件"
	var b []byte
	var err error
	if file != "" {
		if b, err = os.ReadFile(file); err != nil {
			return "", usagef("无法读取 --file：%v\n修复操作：检查 --file 路径是否正确（相对路径按当前目录解析）", err)
		}
	} else {
		in := cmd.InOrStdin()
		if f, ok := in.(*os.File); ok {
			if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
				return "", usagef(missing)
			}
		}
		if b, err = io.ReadAll(in); err != nil {
			return "", err
		}
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return "", usagef("%s；本次输入为空", missing)
	}
	return string(b), nil
}
