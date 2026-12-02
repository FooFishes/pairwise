// Package mcp 是 stdio MCP Server: 把工具调用映射为对常驻进程的 RPC, 文本内容与等价 CLI 子命令的输出一致,
// structuredContent 为响应 JSON.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/client"
	"github.com/FooFishes/pairwise/internal/daemon"
	"github.com/FooFishes/pairwise/internal/output"
)

// heartbeat 是阻塞等待期间进度通知的间隔, 小于宿主的工具空闲超时.
const heartbeat = 15 * time.Second

// server 持有 pair mcp 进程的工作目录与会话标签.
type server struct {
	dir     string
	session string
}

// Serve 在 stdin/stdout 上运行 MCP Server, 直到宿主关闭连接或 ctx 结束.
func Serve(ctx context.Context) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	s := &server{dir: dir, session: os.Getenv("CLAUDE_CODE_SESSION_ID")}
	if s.session == "" {
		s.session = fmt.Sprintf("mcp-%d", os.Getpid())
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "pair", Version: daemon.Version}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "status", Description: "查看文档概况、待核对计数与等待中的请求"}, s.status)
	mcp.AddTool(srv, &mcp.Tool{Name: "list", Description: "列出模块与流程文档"}, s.list)
	mcp.AddTool(srv, &mcp.Tool{Name: "show", Description: "查看文档或区块原文, 其后按区块标注状态 (已确认规则必须遵守), 附整文件 base"}, s.show)
	mcp.AddTool(srv, &mcp.Tool{Name: "lookup", Description: "根据源码路径反查关联的模块文档"}, s.lookup)
	mcp.AddTool(srv, &mcp.Tool{Name: "update", Description: "三路合并更新文档或单个区块; 更新已存在的文档须带 show 给出的 base"}, s.update)
	mcp.AddTool(srv, &mcp.Tool{Name: "ask", Description: "提交决策卡片并阻塞到开发者拍板; body 必须含 pw:compare 方案对比容器"}, s.ask)
	mcp.AddTool(srv, &mcp.Tool{Name: "review", Description: "请开发者过目文档区块并阻塞到回应, 带回意见与开发者的改动"}, s.review)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

type none struct{}

type listIn struct {
	Kind string `json:"kind,omitempty" jsonschema:"module 或 flow, 省略时列出全部"`
}

type showIn struct {
	Target string `json:"target" jsonschema:"文档 ID 或 module#sec"`
}

type lookupIn struct {
	Paths []string `json:"paths" jsonschema:"源码路径, 相对路径按工作树内的当前目录解析"`
}

type updateIn struct {
	Target   string `json:"target" jsonschema:"文档 ID 或 module#sec"`
	Content  string `json:"content" jsonschema:"target 为文档时是含 Frontmatter 的完整文档; 为区块时是该区块, 首行为 '## 标题 <!-- #sec -->' 时整体替换, 否则只替换正文"`
	Base     string `json:"base,omitempty" jsonschema:"show 给出的整文件 base, 新建文档时省略"`
	Kind     string `json:"kind,omitempty" jsonschema:"新建文档的类型: module (默认) 或 flow"`
	Baseline bool   `json:"baseline,omitempty" jsonschema:"本次新增的区块以已确认状态入库, 用于首次从已有代码抽出文档"`
}

type askIn struct {
	Title         string   `json:"title" jsonschema:"决策标题"`
	Body          string   `json:"body" jsonschema:"决策卡片正文 Markdown, 必须含 pw:compare 容器"`
	Targets       []string `json:"targets,omitempty" jsonschema:"受影响的区块, 不带 @ 的 module#sec"`
	DefaultOption string   `json:"default_option,omitempty" jsonschema:"开发者跳过时采用的方案 ID"`
}

type reviewIn struct {
	Targets []string `json:"targets" jsonschema:"请开发者过目的文档 ID 或 module#sec"`
	Title   string   `json:"title,omitempty" jsonschema:"请求标题, 默认按目标生成"`
	Message string   `json:"message,omitempty" jsonschema:"给开发者的说明"`
}

func (s *server) status(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, any, error) {
	return call(ctx, s, func(c *client.Client) (*pairv1.StatusResponse, error) {
		return c.Status(ctx, &pairv1.StatusRequest{})
	}, output.Status)
}

func (s *server) list(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
	kinds := map[string]pairv1.DocKind{"": 0, "module": pairv1.DocKind_DOC_KIND_MODULE, "flow": pairv1.DocKind_DOC_KIND_FLOW}
	kind, ok := kinds[in.Kind]
	if !ok {
		return nil, nil, errors.New("kind 只能是 module 或 flow\n修复操作: 传 kind=module 或 kind=flow, 或省略 kind 列出全部")
	}
	return call(ctx, s, func(c *client.Client) (*pairv1.ListDocsResponse, error) {
		return c.ListDocs(ctx, &pairv1.ListDocsRequest{Kind: kind})
	}, func(res *pairv1.ListDocsResponse) string { return output.List(res, kind) })
}

func (s *server) show(ctx context.Context, _ *mcp.CallToolRequest, in showIn) (*mcp.CallToolResult, any, error) {
	return call(ctx, s, func(c *client.Client) (*pairv1.ShowResponse, error) {
		return c.Show(ctx, &pairv1.ShowRequest{Target: in.Target})
	}, output.Show)
}

func (s *server) lookup(ctx context.Context, _ *mcp.CallToolRequest, in lookupIn) (*mcp.CallToolResult, any, error) {
	paths := make([]string, len(in.Paths))
	for i, p := range in.Paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.dir, p)
		}
		paths[i] = p
	}
	return call(ctx, s, func(c *client.Client) (*pairv1.LookupResponse, error) {
		return c.Lookup(ctx, &pairv1.LookupRequest{Paths: paths})
	}, output.Lookup)
}

func (s *server) update(ctx context.Context, _ *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, any, error) {
	if in.Kind == "" {
		in.Kind = "module"
	}
	return call(ctx, s, func(c *client.Client) (*pairv1.UpdateResponse, error) {
		return c.Update(ctx, &pairv1.UpdateRequest{Target: in.Target, Content: in.Content, Base: in.Base, Kind: in.Kind, Baseline: in.Baseline})
	}, func(res *pairv1.UpdateResponse) string { return output.Update(in.Target, res) })
}

func (s *server) ask(ctx context.Context, req *mcp.CallToolRequest, in askIn) (*mcp.CallToolResult, any, error) {
	return s.block(ctx, req, func(c *client.Client, ref *pairv1.SessionRef) (*pairv1.Interaction, error) {
		res, err := c.Ask(ctx, &pairv1.AskRequest{Session: ref, Title: in.Title, Body: in.Body, Targets: in.Targets, DefaultOption: in.DefaultOption})
		return res.GetRequest(), err
	})
}

func (s *server) review(ctx context.Context, req *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, any, error) {
	return s.block(ctx, req, func(c *client.Client, ref *pairv1.SessionRef) (*pairv1.Interaction, error) {
		res, err := c.Review(ctx, &pairv1.ReviewRequest{Session: ref, Title: in.Title, Message: in.Message, Targets: in.Targets})
		return res.GetRequest(), err
	})
}

// block 创建请求后一直等到开发者回应. 以 cancel_on_disconnect 等待: 工具调用被取消或本进程退出时
// 常驻进程把请求标为已取消. 常驻进程自身关闭不算取消, 重新连接 (必要时拉起) 后续等同一请求.
func (s *server) block(ctx context.Context, req *mcp.CallToolRequest,
	create func(*client.Client, *pairv1.SessionRef) (*pairv1.Interaction, error)) (*mcp.CallToolResult, any, error) {
	c, err := client.DialAny(ctx, s.dir)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	ref := &pairv1.SessionRef{Id: s.session, Cwd: s.dir}
	if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
		ref.Client = p.ClientInfo.Name
	}
	r, err := create(c, ref)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	stop := progress(ctx, req)
	defer stop()
	for {
		res, err := c.Wait(ctx, &pairv1.WaitRequest{Id: r.Id, CancelOnDisconnect: true})
		if err == nil {
			return result(res, output.Request(res.Request))
		}
		if connect.CodeOf(err) != connect.CodeUnavailable || ctx.Err() != nil {
			return nil, nil, toolErr(err)
		}
		if c, err = client.DialAny(ctx, s.dir); err != nil {
			return nil, nil, toolErr(err)
		}
	}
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
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: float64(n), Message: "等待开发者回应"})
		}
	}()
	return cancel
}

// call 连接常驻进程执行一次 RPC 并渲染结果.
func call[Res proto.Message](ctx context.Context, s *server, rpc func(*client.Client) (Res, error), text func(Res) string) (*mcp.CallToolResult, any, error) {
	c, err := client.DialAny(ctx, s.dir)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	res, err := rpc(c)
	if err != nil {
		return nil, nil, toolErr(err)
	}
	return result(res, text(res))
}

// result 以 CLI 文本为内容, 响应 JSON 为 structuredContent.
func result(res proto.Message, text string) (*mcp.CallToolResult, any, error) {
	b, err := protojson.Marshal(res)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, json.RawMessage(b), nil
}

// toolErr 返回工具错误的文本. 常驻进程生成的业务错误只取其 Message, 其中已带修复操作;
// 常驻进程不认识的接口说明 pair mcp 与常驻进程版本不一致.
func toolErr(err error) error {
	ce, ok := errors.AsType[*connect.Error](err)
	switch {
	case !ok || ce.Message() == "":
		return err
	case ce.Code() == connect.CodeUnimplemented:
		return fmt.Errorf("%s\n修复操作: pair mcp 与常驻进程版本不一致, 重启宿主会话以加载当前版本; 仍失败时执行 `pair serve --stop` 后重试", ce.Message())
	}
	return errors.New(ce.Message())
}
