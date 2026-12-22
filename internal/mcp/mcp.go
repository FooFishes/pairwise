// Package mcp 是 stdio MCP Server: 把工具调用映射为对常驻进程的 RPC, 结果只有文本内容, 与等价 CLI 子命令的输出一致.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/client"
	"github.com/FooFishes/pairwise/internal/output"
	"github.com/FooFishes/pairwise/internal/repo"
)

// heartbeat 是阻塞等待期间进度通知的间隔, 小于宿主的工具空闲超时.
const heartbeat = 15 * time.Second

// server 持有 pair mcp 进程的工作目录与会话标签.
type server struct {
	dir     string
	session string
}

// Serve 在 stdin/stdout 上运行 MCP Server, 直到宿主关闭连接或 ctx 结束. version 为向宿主报告的版本.
func Serve(ctx context.Context, version string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	s := &server{dir: dir, session: os.Getenv("CLAUDE_CODE_SESSION_ID")}
	if s.session == "" {
		s.session = fmt.Sprintf("mcp-%d", os.Getpid())
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "pair", Version: version}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "status", Description: "查看文档概况、待核对计数与等待中的请求"}, s.status)
	mcp.AddTool(srv, &mcp.Tool{Name: "list", Description: "列出模块与流程文档"}, s.list)
	mcp.AddTool(srv, &mcp.Tool{Name: "show", Description: "查看文档或区块原文，附各区块状态标注（已确认规则必须遵守）与基准哈希；sketch 或 overview 为真时只输出草图源码"}, s.show)
	mcp.AddTool(srv, &mcp.Tool{Name: "lookup", Description: "根据源码路径反查关联的模块文档"}, s.lookup)
	mcp.AddTool(srv, &mcp.Tool{Name: "update", Description: "三路合并更新文档或单个区块及其草图；更新已有文档必须携带 show 输出的 base"}, s.update)
	mcp.AddTool(srv, &mcp.Tool{Name: "delete", Description: "删除文档及其全部草图；每篇文档都要携带 show 输出的 base，互相引用的文档一起删除"}, s.delete)
	mcp.AddTool(srv, &mcp.Tool{Name: "ask", Description: "提交决策卡片并阻塞等待开发者决策；body 必须包含方案对比块 ```compare"}, s.ask)
	mcp.AddTool(srv, &mcp.Tool{Name: "review", Description: "发起文档审阅并阻塞等待开发者回应，返回意见与修改差异"}, s.review)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

type none struct{}

type listIn struct {
	Kind string `json:"kind,omitempty" jsonschema:"文档类型：module 或 flow（省略时列出全部）"`
}

type showIn struct {
	Target   string `json:"target" jsonschema:"文档 ID 或 module#sec"`
	Sketch   bool   `json:"sketch,omitempty" jsonschema:"只输出区块（及其小节）的草图源码，target 须为 module#sec"`
	Overview bool   `json:"overview,omitempty" jsonschema:"只输出前言区的总览草图源码，target 须为文档 ID"`
}

type lookupIn struct {
	Paths []string `json:"paths" jsonschema:"源码路径（相对路径按工作树当前目录解析）"`
}

type updateIn struct {
	Target   string            `json:"target" jsonschema:"文档 ID 或 module#sec"`
	Content  string            `json:"content,omitempty" jsonschema:"target 为文档时传入含 Frontmatter 的完整文档；为区块时传入该区块，首行为 '## 标题 {#sec}' 时整体替换，否则仅替换正文；只交回草图时省略"`
	Sketch   string            `json:"sketch,omitempty" jsonschema:"target 为区块时，该区块的草图源码（<sketch> 根元素）"`
	Sketches map[string]string `json:"sketches,omitempty" jsonschema:"草图源码，键为草图位置：区块写 sec，小节写 sec/sub"`
	Overview *string           `json:"overview,omitempty" jsonschema:"target 为文档时，前言区的总览草图源码"`
	Base     string            `json:"base,omitempty" jsonschema:"show 输出的基准哈希（新建文档时省略）"`
	Kind     string            `json:"kind,omitempty" jsonschema:"新建文档类型：module（默认）或 flow"`
	Baseline bool              `json:"baseline,omitempty" jsonschema:"将本次新增区块以已确认状态入库，适用于首次从已有代码抽取文档"`
}

type deleteIn struct {
	Docs []deleteDoc `json:"docs" jsonschema:"待删除的文档；互相引用的文档写在同一次调用中"`
}

type deleteDoc struct {
	ID   string `json:"id" jsonschema:"文档 ID"`
	Base string `json:"base" jsonschema:"show 输出的基准哈希"`
}

type askIn struct {
	Title         string   `json:"title" jsonschema:"决策标题"`
	Body          string   `json:"body" jsonschema:"决策卡片 Markdown 正文，必须包含方案对比块 compare：首行为三个反引号加 compare 与标题，每个方案以 '#### 方案 A {#opt-a}' 开头"`
	Targets       []string `json:"targets,omitempty" jsonschema:"受影响的区块（不带 @ 的 module#sec）"`
	DefaultOption string   `json:"default_option,omitempty" jsonschema:"开发者选择使用默认方案时采用的方案 ID"`
	Multiple      bool     `json:"multiple,omitempty" jsonschema:"方案之间不互斥、可以同时采用多个时设为 true，开发者可多选"`
}

type reviewIn struct {
	Targets []string `json:"targets" jsonschema:"待开发者审阅的文档 ID 或 module#sec"`
	Title   string   `json:"title,omitempty" jsonschema:"请求标题（默认按目标自动生成）"`
	Message string   `json:"message,omitempty" jsonschema:"附带给开发者的审阅说明"`
}

func (s *server) status(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, any, error) {
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.StatusResponse, error) {
		return c.Status(ctx, &pairv1.StatusRequest{Project: project})
	}, output.Status)
}

func (s *server) list(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
	kinds := map[string]pairv1.DocKind{"": 0, "module": pairv1.DocKind_DOC_KIND_MODULE, "flow": pairv1.DocKind_DOC_KIND_FLOW}
	kind, ok := kinds[in.Kind]
	if !ok {
		return nil, nil, errors.New("kind 仅支持 module 或 flow\n修复操作：传入 kind=module 或 kind=flow，或省略 kind 以列出全部")
	}
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.ListDocsResponse, error) {
		return c.ListDocs(ctx, &pairv1.ListDocsRequest{Project: project, Kind: kind})
	}, func(res *pairv1.ListDocsResponse) string { return output.List(res, kind) })
}

func (s *server) show(ctx context.Context, _ *mcp.CallToolRequest, in showIn) (*mcp.CallToolResult, any, error) {
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.ShowResponse, error) {
		return c.Show(ctx, &pairv1.ShowRequest{Project: project, Target: in.Target, Sketch: in.Sketch, Overview: in.Overview})
	}, func(res *pairv1.ShowResponse) string { return output.Show(res, in.Sketch || in.Overview) })
}

func (s *server) lookup(ctx context.Context, _ *mcp.CallToolRequest, in lookupIn) (*mcp.CallToolResult, any, error) {
	paths := make([]string, len(in.Paths))
	for i, p := range in.Paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.dir, p)
		}
		paths[i] = p
	}
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.LookupResponse, error) {
		return c.Lookup(ctx, &pairv1.LookupRequest{Project: project, Paths: paths})
	}, output.Lookup)
}

func (s *server) delete(ctx context.Context, req *mcp.CallToolRequest, in deleteIn) (*mcp.CallToolResult, any, error) {
	r := &pairv1.DeleteRequest{}
	for _, d := range in.Docs {
		r.Targets = append(r.Targets, &pairv1.DeleteTarget{Id: d.ID, Base: d.Base})
	}
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.DeleteResponse, error) {
		r.Project, r.Session = project, s.ref(req)
		return c.Delete(ctx, r)
	}, output.Delete)
}

func (s *server) update(ctx context.Context, req *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, any, error) {
	if in.Kind == "" {
		in.Kind = "module"
	}
	sketches := map[string]string{}
	for k, v := range in.Sketches {
		sketches[k] = v
	}
	if in.Sketch != "" {
		_, sec, ok := strings.Cut(in.Target, "#")
		if !ok {
			return nil, nil, errors.New("sketch 只用于区块目标\n修复操作：target 写成 module#sec，或改用 sketches 写明草图位置")
		}
		sketches[sec] = in.Sketch
	}
	return call(ctx, s, func(c *client.Client, project string) (*pairv1.UpdateResponse, error) {
		return c.Update(ctx, &pairv1.UpdateRequest{Project: project, Target: in.Target, Content: in.Content, Base: in.Base, Kind: in.Kind,
			Baseline: in.Baseline, Sketches: sketches, Overview: in.Overview, Session: s.ref(req)})
	}, func(res *pairv1.UpdateResponse) string { return output.Update(in.Target, res) })
}

func (s *server) ask(ctx context.Context, req *mcp.CallToolRequest, in askIn) (*mcp.CallToolResult, any, error) {
	return s.block(ctx, req, func(c *client.Client, project string, ref *pairv1.SessionRef) (*pairv1.Interaction, error) {
		res, err := c.Ask(ctx, &pairv1.AskRequest{Project: project, Session: ref, Title: in.Title, Body: in.Body, Targets: in.Targets,
			DefaultOption: in.DefaultOption, Multiple: in.Multiple})
		return res.GetRequest(), err
	})
}

func (s *server) review(ctx context.Context, req *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, any, error) {
	return s.block(ctx, req, func(c *client.Client, project string, ref *pairv1.SessionRef) (*pairv1.Interaction, error) {
		res, err := c.Review(ctx, &pairv1.ReviewRequest{Project: project, Session: ref, Title: in.Title, Message: in.Message, Targets: in.Targets})
		return res.GetRequest(), err
	})
}

// dial 连接常驻进程 (接受任意版本, 必要时拉起) 并打开工作目录所在工作树的项目, 返回项目 ID.
// 工作树是否已初始化在本进程内先行判断, 未初始化时不拉起常驻进程.
func (s *server) dial(ctx context.Context) (*client.Client, string, error) {
	r, err := repo.Open(ctx, s.dir)
	if err != nil {
		return nil, "", err
	}
	c, err := client.DialAny(ctx)
	if err != nil {
		return nil, "", err
	}
	p, err := c.Project(ctx, r.Root())
	if err != nil {
		return nil, "", err
	}
	return c, p.Id, nil
}

// block 创建请求后一直等到开发者回应. 以 cancel_on_disconnect 等待: 工具调用被取消或本进程退出时
// 常驻进程把请求标为已取消. 常驻进程自身关闭不算取消, 重新连接 (必要时拉起) 后续等同一请求.
func (s *server) block(ctx context.Context, req *mcp.CallToolRequest,
	create func(*client.Client, string, *pairv1.SessionRef) (*pairv1.Interaction, error)) (*mcp.CallToolResult, any, error) {
	c, project, err := s.dial(ctx)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	r, err := create(c, project, s.ref(req))
	if err != nil {
		return nil, nil, toolErr(err)
	}
	stop := progress(ctx, req)
	defer stop()
	for {
		res, err := c.Wait(ctx, &pairv1.WaitRequest{Project: project, Id: r.Id, CancelOnDisconnect: true})
		if err == nil {
			return result(output.Request(res.Request))
		}
		if connect.CodeOf(err) != connect.CodeUnavailable || ctx.Err() != nil {
			return nil, nil, toolErr(err)
		}
		if c, project, err = s.dial(ctx); err != nil {
			return nil, nil, toolErr(err)
		}
	}
}

// ref 返回本会话的标签: 会话 ID、宿主名与工作目录.
func (s *server) ref(req *mcp.CallToolRequest) *pairv1.SessionRef {
	ref := &pairv1.SessionRef{Id: s.session, Cwd: s.dir}
	if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
		ref.Client = p.ClientInfo.Name
	}
	return ref
}

// progress 在请求带进度令牌时定期发送进度通知, 重置宿主的工具空闲计时. 返回停止函数.
func progress(ctx context.Context, req *mcp.CallToolRequest) (stop func()) {
	token := req.Params.GetProgressToken()
	if token == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		tick := time.NewTicker(heartbeat)
		defer tick.Stop()
		for n := 1; ; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			// 通知失败只影响空闲计时, 等待本身不受影响.
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: float64(n), Message: "正在等待开发者回应…"})
		}
	}()
	return cancel
}

// call 在工作目录所在的项目上执行一次 RPC 并渲染结果.
func call[Res proto.Message](ctx context.Context, s *server, rpc func(c *client.Client, project string) (Res, error), text func(Res) string) (*mcp.CallToolResult, any, error) {
	c, project, err := s.dial(ctx)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	res, err := rpc(c, project)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	return result(text(res))
}

// result 以 CLI 文本为唯一内容. 不附 structuredContent: Claude Code 有它时只把 JSON 交给模型, 「下一步」随之丢失.
func result(text string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

// toolErr 返回工具错误的文本. 常驻进程生成的业务错误只取其 Message, 其中已带修复操作;
// 常驻进程不认识的接口说明 pair mcp 与常驻进程版本不一致.
func toolErr(err error) error {
	ce, ok := errors.AsType[*connect.Error](err)
	switch {
	case !ok || ce.Message() == "":
		return err
	case ce.Code() == connect.CodeUnimplemented:
		return fmt.Errorf("%s\n修复操作：pair mcp 与常驻进程版本不一致，重启宿主会话以加载当前版本；若仍失败，先执行 `pair serve --stop` 再重试", ce.Message())
	}
	return errors.New(ce.Message())
}
