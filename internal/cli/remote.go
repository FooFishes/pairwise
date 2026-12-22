package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cli/browser"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/proto"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/client"
	"github.com/FooFishes/pairwise/internal/daemon"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/gitx"
	"github.com/FooFishes/pairwise/internal/hook"
	"github.com/FooFishes/pairwise/internal/mcp"
	"github.com/FooFishes/pairwise/internal/output"
	"github.com/FooFishes/pairwise/internal/repo"
)

// 本文件中的命令经 Unix Socket 调用常驻进程, 未运行时自动拉起.

func (a *app) serveCmd() *cobra.Command {
	var open, stop bool
	cmd := &cobra.Command{
		Use:   "serve [--open] [--stop]",
		Short: "启动或连接常驻进程并输出工作台地址（可在任意目录执行）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, out := cmd.Context(), cmd.OutOrStdout()
			if stop {
				stopped, err := client.Stop(ctx)
				if err != nil {
					return err
				}
				if a.json {
					return writeObject(out, "stopped", stopped)
				}
				msg := "常驻进程未运行"
				if stopped {
					msg = "已停止常驻进程"
				}
				_, err = fmt.Fprintf(out, "%s\n下一步：无需处理，下次执行依赖常驻进程的 pair 命令时将自动拉起\n", msg)
				return err
			}
			c, err := client.Dial(ctx)
			if err != nil {
				return err
			}
			ping, err := c.Ping(ctx, &pairv1.PingRequest{})
			if err != nil {
				return err
			}
			url, auth, err := c.UIURL(ctx)
			if err != nil {
				return err
			}
			// 在已初始化的工作树中执行时顺带登记项目, 工作台直接打开它; 其余目录只打开工作台.
			var project *pairv1.Project
			if dir, err := os.Getwd(); err == nil {
				if r, err := repo.Open(ctx, dir); err == nil {
					if project, err = c.Project(ctx, r.Root()); err != nil {
						return err
					}
					url += "#/p/" + project.Id
				}
			}
			if a.json {
				err = writeObject(out, "daemon", ping, "project", project, "url", url, "auth", auth)
			} else {
				_, err = io.WriteString(out, output.Serve(ping, project, url, auth))
			}
			if err != nil || !open {
				return err
			}
			if err := browser.OpenURL(url); err != nil {
				return fmt.Errorf("无法打开浏览器：%w；请手动打开上方地址", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&open, "open", false, "在系统默认浏览器中打开工作台")
	cmd.Flags().BoolVar(&stop, "stop", false, "停止常驻进程")
	cmd.MarkFlagsMutuallyExclusive("open", "stop")
	return cmd
}

func (a *app) projectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "管理登记在常驻进程中的项目",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "add [<dir>]",
			Short: "登记目录所在的工作树（默认当前目录；在项目中执行其他命令时也会自动登记）",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ctx := cmd.Context()
				dir, err := filepath.Abs(strings.Join(args, ""))
				if err != nil {
					return err
				}
				r, err := repo.Open(ctx, dir)
				if err != nil {
					return err
				}
				c, err := client.Dial(ctx)
				if err != nil {
					return err
				}
				p, err := c.Project(ctx, r.Root())
				if err != nil {
					return err
				}
				return a.reply(cmd, p, output.ProjectAdded(p))
			},
		},
		&cobra.Command{
			Use:   "remove [<dir>|<id>]",
			Short: "取消登记项目（默认当前目录所在的项目），不改动工作树中的任何文件",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ctx := cmd.Context()
				c, err := client.Dial(ctx)
				if err != nil {
					return err
				}
				list, err := c.ListProjects(ctx, &pairv1.ListProjectsRequest{})
				if err != nil {
					return err
				}
				p, err := findProject(ctx, list.Projects, strings.Join(args, ""))
				if err != nil {
					return err
				}
				if _, err := c.RemoveProject(ctx, &pairv1.RemoveProjectRequest{Id: p.Id}); err != nil {
					return err
				}
				return a.reply(cmd, p, output.ProjectRemoved(p))
			},
		},
		&cobra.Command{
			Use:   "list",
			Short: "列出已登记的项目",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				ctx := cmd.Context()
				c, err := client.Dial(ctx)
				if err != nil {
					return err
				}
				res, err := c.ListProjects(ctx, &pairv1.ListProjectsRequest{})
				if err != nil {
					return err
				}
				return a.reply(cmd, res, output.Projects(res))
			},
		},
	)
	return cmd
}

// findProject 按项目 ID 或目录在已登记的项目中查找; arg 为空时取当前目录.
// 目录按所在工作树的根目录匹配, 目录已不存在时按路径本身匹配, 使失效的项目也能被移除.
func findProject(ctx context.Context, projects []*pairv1.Project, arg string) (*pairv1.Project, error) {
	byID := func(p *pairv1.Project) bool { return p.Id == arg }
	if i := slices.IndexFunc(projects, byID); arg != "" && i >= 0 {
		return projects[i], nil
	}
	dir, err := filepath.Abs(arg)
	if err != nil {
		return nil, err
	}
	if g, err := gitx.Open(ctx, dir); err == nil {
		dir = g.Root
	}
	if i := slices.IndexFunc(projects, func(p *pairv1.Project) bool { return p.Root == dir }); i >= 0 {
		return projects[i], nil
	}
	return nil, fmt.Errorf("%s 不是已登记的项目。\n修复操作：执行 `pair project list` 查看已登记的项目及其 ID", cmp.Or(arg, dir))
}

func (a *app) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "查看文档概况、待核对计数与等待中的请求",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.StatusResponse, error) {
				return c.Status(ctx, &pairv1.StatusRequest{Project: project})
			}, output.Status)
		},
	}
}

var listKinds = map[string]pairv1.DocKind{
	"modules": pairv1.DocKind_DOC_KIND_MODULE,
	"flows":   pairv1.DocKind_DOC_KIND_FLOW,
}

func (a *app) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "list [modules|flows]",
		Short:     "列出模块与流程文档",
		ValidArgs: []string{"modules", "flows"},
		Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			var kind pairv1.DocKind
			if len(args) > 0 {
				kind = listKinds[args[0]]
			}
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.ListDocsResponse, error) {
				return c.ListDocs(ctx, &pairv1.ListDocsRequest{Project: project, Kind: kind})
			}, func(res *pairv1.ListDocsResponse) string { return output.List(res, kind) })
		},
	}
}

func (a *app) showCmd() *cobra.Command {
	var sketch, overview bool
	cmd := &cobra.Command{
		Use:   "show <id[#sec]> [--sketch | --overview]",
		Short: "查看文档或区块原文、状态标注与基准哈希；--sketch 与 --overview 只输出草图源码",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.ShowResponse, error) {
				return c.Show(ctx, &pairv1.ShowRequest{Project: project, Target: args[0], Sketch: sketch, Overview: overview})
			}, func(res *pairv1.ShowResponse) string { return output.Show(res, sketch || overview) })
		},
	}
	cmd.Flags().BoolVar(&sketch, "sketch", false, "只输出区块（及其小节）的草图源码，需要 <id#sec>")
	cmd.Flags().BoolVar(&overview, "overview", false, "只输出前言区的总览草图源码，需要 <id>")
	return cmd
}

func (a *app) exportCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "export [<id>...] [--out <dir>]",
		Short: "导出适合阅读的 Markdown（省略 id 时导出全部文档）",
		Long: "导出去掉 Frontmatter、锚点、草图引用与规则编号，带类型的块展开为小标题或引用块，引用写成被引用的标题。\n" +
			"结果写到标准输出；指定 --out 时每篇文档写成 <dir>/<id>.md。导出是单向的，结果不提交进仓库。",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, project, err := dial(cmd)
			if err != nil {
				return err
			}
			res, err := c.Export(cmd.Context(), &pairv1.ExportRequest{Project: project, Ids: args})
			if err != nil {
				return err
			}
			if out == "" {
				if a.json {
					return a.reply(cmd, res, "")
				}
				var parts []string
				for _, d := range res.Docs {
					parts = append(parts, d.Markdown)
				}
				_, err := io.WriteString(cmd.OutOrStdout(), strings.Join(parts, "\n"))
				return err
			}
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			var files []string
			for _, d := range res.Docs {
				path := filepath.Join(out, d.Id+".md")
				if err := os.WriteFile(path, []byte(d.Markdown), 0o644); err != nil {
					return err
				}
				files = append(files, path)
			}
			return a.reply(cmd, res, output.Exported(out, files))
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "每篇文档写成 `dir`/<id>.md")
	return cmd
}

func (a *app) lookupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "lookup <path...>",
		Short: "根据源码路径反查关联的模块文档",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths := make([]string, len(args))
			for i, p := range args {
				abs, err := filepath.Abs(p)
				if err != nil {
					return err
				}
				paths[i] = abs
			}
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.LookupResponse, error) {
				return c.Lookup(ctx, &pairv1.LookupRequest{Project: project, Paths: paths})
			}, output.Lookup)
		},
	}
}

func (a *app) updateCmd() *cobra.Command {
	var (
		file, base, kind, overview string
		sketches                   []string
		baseline                   bool
	)
	cmd := &cobra.Command{
		Use:   "update <id[#sec]> [--file <doc.md>] [--base <hash>] [--sketch [<key>=]<file>]... [--overview <file>] [--kind module|flow] [--baseline]",
		Short: "三路合并更新文档或区块及其草图（未指定 --file 时从 stdin 读取）",
		Long: "update <id> 接受含 Frontmatter 的完整文档；update <id#sec> 接受单个区块。\n" +
			"区块输入首行为 `## 标题 {#sec}` 时整体替换区块，否则保留原标题仅替换正文。新增或改动的条目由常驻进程自动标记为待核对。\n" +
			"草图与文字一次写入：区块目标用 `--sketch <file>`；小节与整篇文档目标用 `--sketch <sec>=<file>` 或 `--sketch <sec>/<sub>=<file>`，可重复；" +
			"总览草图用 `--overview <file>`。只改草图时可以不提供文字输入。\n" +
			"更新已有文档必须携带 `pair show` 输出的 --base。使用 --baseline 可将本次新增区块以已确认状态入库，适用于首次从已有代码抽取文档。",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if kind != "module" && kind != "flow" {
				return usagef("--kind 仅支持 module 或 flow")
			}
			req := &pairv1.UpdateRequest{Target: args[0], Base: base, Kind: kind, Baseline: baseline, Sketches: map[string]string{}}
			_, sec, _ := strings.Cut(args[0], "#")
			for _, v := range sketches {
				key, path, ok := strings.Cut(v, "=")
				if !ok {
					if sec == "" {
						return usagef("整篇文档目标的 --sketch 需要写明位置\n修复操作：写成 `--sketch <sec>=<file>` 或 `--sketch <sec>/<sub>=<file>`")
					}
					key, path = sec, v
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return usagef("无法读取 --sketch：%v\n修复操作：检查草图文件路径是否正确（相对路径按当前目录解析）", err)
				}
				req.Sketches[key] = string(b)
			}
			if overview != "" {
				b, err := os.ReadFile(overview)
				if err != nil {
					return usagef("无法读取 --overview：%v\n修复操作：检查草图文件路径是否正确（相对路径按当前目录解析）", err)
				}
				req.Overview = proto.String(string(b))
			}
			var err error
			if len(req.Sketches) > 0 || req.Overview != nil {
				req.Content, err = readOptional(cmd, file)
			} else {
				req.Content, err = readInput(cmd, file)
			}
			if err != nil {
				return err
			}
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.UpdateResponse, error) {
				req.Project, req.Session = project, a.sessionRef()
				return c.Update(ctx, req)
			}, func(res *pairv1.UpdateResponse) string { return output.Update(args[0], res) })
		},
	}
	f := cmd.Flags()
	f.StringVarP(&file, "file", "f", "", "输入文件路径")
	f.StringArrayVar(&sketches, "sketch", nil, "草图文件：区块目标写 `<file>`，否则写 <sec>=<file> 或 <sec>/<sub>=<file>；可重复")
	f.StringVar(&overview, "overview", "", "前言区的总览草图文件 `file`")
	f.StringVar(&base, "base", "", "pair show 输出的基准哈希 `hash`")
	f.StringVar(&kind, "kind", "module", "新建文档类型：module 或 flow")
	f.BoolVar(&baseline, "baseline", false, "将本次新增区块以已确认状态入库")
	return cmd
}

func (a *app) deleteCmd() *cobra.Command {
	var bases []string
	cmd := &cobra.Command{
		Use:   "delete <id>... --base <hash>...",
		Short: "删除文档及其全部草图（一次可删除多篇）",
		Long: "每篇文档都要携带 `pair show <id>` 输出的 --base，按文档的顺序重复 --base。\n" +
			"有等待中的请求涉及这些文档，或其他文档还引用它们时，一篇也不删除；互相引用的文档写进同一条命令一起删除。",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(bases) != len(args) {
				return usagef("--base 的个数（%d）与文档的个数（%d）不一致\n修复操作：按文档的顺序为每篇文档写一个 `--base <hash>`，base 取自 `pair show <id>`", len(bases), len(args))
			}
			req := &pairv1.DeleteRequest{}
			for i, id := range args {
				req.Targets = append(req.Targets, &pairv1.DeleteTarget{Id: id, Base: bases[i]})
			}
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.DeleteResponse, error) {
				req.Project, req.Session = project, a.sessionRef()
				return c.Delete(ctx, req)
			}, output.Delete)
		},
	}
	cmd.Flags().StringArrayVar(&bases, "base", nil, "pair show 输出的基准哈希 `hash`，按文档的顺序重复")
	return cmd
}

func (a *app) confirmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "confirm <id[#sec]>",
		Short: "确认区块：写入 confirmed_hash 并清空待核对条目（省略 #sec 时确认全部区块）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return rpc(a, cmd, func(c *client.Client, ctx context.Context, project string) (*pairv1.ConfirmResponse, error) {
				return c.Confirm(ctx, &pairv1.ConfirmRequest{Project: project, Target: args[0]})
			}, output.Confirm)
		},
	}
}

// askCard 是 pair ask 输入的 Frontmatter.
type askCard struct {
	Title         string   `yaml:"title"`
	Targets       []string `yaml:"targets"`
	DefaultOption string   `yaml:"default_option"`
	Multiple      bool     `yaml:"multiple"`
}

func (a *app) askCmd() *cobra.Command {
	var (
		file    string
		timeout int32
	)
	cmd := &cobra.Command{
		Use:   "ask [--file <card.md>] [--timeout <s>]",
		Short: "提交决策卡片并等待开发者决策（未指定 --file 时从 stdin 读取）",
		Long: "输入为带 Frontmatter 的 Markdown：Frontmatter 包含 title，可选 targets（不带 @ 的 module#sec 列表）、default_option，\n" +
			"以及方案不互斥、可多选时的 multiple: true；" +
			"正文必须包含方案对比块 ```compare。等待超过 --timeout 时返回续等命令 `pair wait <request-id>`，请求保持等待状态。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in, err := readInput(cmd, file)
			if err != nil {
				return err
			}
			text, end, err := doc.SplitFront([]byte(in))
			if err != nil {
				return usagef("%v\n修复操作：使用 `---` 行开始与结束 Frontmatter", err)
			}
			var fm askCard
			if end > 0 {
				f, err := doc.ParseFront(text)
				if err == nil {
					err = f.Node.Decode(&fm)
				}
				if err != nil {
					return usagef("无法解析决策卡片的 Frontmatter：%v\n修复操作：Frontmatter 仅可包含 title、targets、default_option 与 multiple", err)
				}
			}
			c, project, err := dial(cmd)
			if err != nil {
				return err
			}
			res, err := c.Ask(cmd.Context(), &pairv1.AskRequest{Project: project, Session: a.sessionRef(), Title: fm.Title, Body: in[end:],
				Targets: fm.Targets, DefaultOption: fm.DefaultOption, Multiple: fm.Multiple})
			if err != nil {
				return err
			}
			return a.wait(cmd, c, project, res.Request.Id, timeout)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "决策卡片文件路径")
	cmd.Flags().Int32Var(&timeout, "timeout", 0, "单次等待秒数（默认读取 config.toml 中的 ask_wait_timeout_secs）")
	return cmd
}

func (a *app) reviewCmd() *cobra.Command {
	var (
		title, message string
		timeout        int32
	)
	cmd := &cobra.Command{
		Use:   "review <id[#sec]>... [--title <t>] [--message <m>] [--timeout <s>]",
		Short: "发起文档审阅并等待开发者回应，返回意见与修改差异",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, project, err := dial(cmd)
			if err != nil {
				return err
			}
			res, err := c.Review(cmd.Context(), &pairv1.ReviewRequest{Project: project, Session: a.sessionRef(), Title: title, Message: message, Targets: args})
			if err != nil {
				return err
			}
			return a.wait(cmd, c, project, res.Request.Id, timeout)
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "请求标题（默认按目标自动生成）")
	cmd.Flags().StringVar(&message, "message", "", "附带给开发者的审阅说明")
	cmd.Flags().Int32Var(&timeout, "timeout", 0, "单次等待秒数（默认读取 config.toml 中的 ask_wait_timeout_secs）")
	return cmd
}

func (a *app) waitCmd() *cobra.Command {
	var timeout int32
	cmd := &cobra.Command{
		Use:   "wait <request-id> [--timeout <s>]",
		Short: "继续等待 ask 或 review 请求的回应",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, project, err := dial(cmd)
			if err != nil {
				return err
			}
			return a.wait(cmd, c, project, args[0], timeout)
		},
	}
	cmd.Flags().Int32Var(&timeout, "timeout", 0, "单次等待秒数（默认读取 config.toml 中的 ask_wait_timeout_secs）")
	return cmd
}

// wait 等待请求结束或超时并输出结果. 超时、跳过与取消都不是错误; 中断等待不取消请求, 可再执行 pair wait 续等.
func (a *app) wait(cmd *cobra.Command, c *client.Client, project, id string, timeout int32) error {
	if timeout <= 0 {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		r, err := repo.Open(cmd.Context(), dir)
		if err != nil {
			return err
		}
		timeout = int32(r.Config.AskWaitTimeoutSecs)
	}
	res, err := c.Wait(cmd.Context(), &pairv1.WaitRequest{Project: project, Id: id, TimeoutSecs: timeout})
	if err != nil {
		return err
	}
	return a.reply(cmd, res, output.Request(res.Request))
}

// sessionRef 返回 CLI 发起请求时的会话标签.
func (a *app) sessionRef() *pairv1.SessionRef {
	cwd, _ := os.Getwd()
	return &pairv1.SessionRef{Id: a.session, Client: "cli", Cwd: cwd}
}

func (a *app) mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "启动 stdio MCP 服务（供宿主调用）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return mcp.Serve(cmd.Context(), daemon.Version)
		},
	}
}

func (a *app) watchCmd() *cobra.Command {
	var (
		jsonl bool
		since int64
	)
	cmd := &cobra.Command{
		Use:   "watch --jsonl [--since <seq>]",
		Short: "持续输出当前项目文档、分支与请求变更的事件流（每行一个 JSON 事件）",
		Long: "持续输出事件流，断线时凭最后收到的序号自动重连并补发。\n" +
			"默认仅输出此后的新事件；订阅方可记录最后处理的 seq，并在重启时通过 --since 补发错过的事件。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, project, err := dial(cmd)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("since") {
				status, err := c.Status(cmd.Context(), &pairv1.StatusRequest{Project: project})
				if err != nil {
					return err
				}
				since = status.LastSeq
			}
			events, _ := c.Events(cmd.Context(), project, since)
			for ev := range events {
				if err := writeJSON(cmd.OutOrStdout(), ev, false); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonl, "jsonl", false, "以 JSON Lines 格式输出")
	cmd.Flags().Int64Var(&since, "since", 0, "从该序号之后开始输出")
	_ = cmd.MarkFlagRequired("jsonl")
	return cmd
}

func (a *app) hookCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hook " + hook.BeforeTool,
		Short: "宿主 PreToolUse Hook：禁止编辑工具直接写入 .pair/（从 stdin 读取宿主 JSON）",
		// 退出码 2 在宿主中表示阻塞, 拦截只经 JSON 输出表达; 参数一律在执行阶段自行校验, 失败只以 1 结束.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := runHook(cmd, args); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "pair hook: %s\n", errMessage(err))
				return exitCode(1)
			}
			return nil
		},
	}
}

// runHook 把宿主 JSON 交给常驻进程中工作树对应的项目, 输出其回应. 不在已初始化的工作树中时静默放行.
func runHook(cmd *cobra.Command, args []string) error {
	if len(args) != 1 || args[0] != hook.BeforeTool {
		return fmt.Errorf("需要恰好一个事件参数：%s", hook.BeforeTool)
	}
	payload, err := io.ReadAll(cmd.InOrStdin())
	if err != nil {
		return err
	}
	// 先按宿主给出的工作目录定位工作树, 输入无法解析时退回当前目录, 未初始化的目录一律不报错.
	in, perr := hook.Parse(payload)
	dir, err := os.Getwd()
	if perr == nil && in.Cwd != "" {
		dir, err = in.Cwd, nil
	}
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	g, err := gitx.Open(ctx, dir)
	if err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(g.Root, repo.Dir)); err != nil {
		return nil
	}
	if perr != nil {
		return perr
	}
	c, err := client.Dial(ctx)
	if err != nil {
		return err
	}
	p, err := c.Project(ctx, g.Root)
	if err != nil {
		return err
	}
	res, err := c.Hook(ctx, &pairv1.HookRequest{Project: p.Id, Event: args[0], Payload: payload})
	if err != nil {
		return err
	}
	_, err = cmd.OutOrStdout().Write(res.Output)
	return err
}

func (a *app) daemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "daemon",
		Short:  "在前台运行常驻进程",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return daemon.Run(cmd.Context(), a.newService)
		},
	}
}
